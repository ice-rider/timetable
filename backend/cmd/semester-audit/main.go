// Command semester-audit checks a frozen, isolated three-layer candidate.
// It never writes to the database, approves a version, or switches preview.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type evidence struct {
	Version          int                       `json:"version"`
	AcademicPeriod   string                    `json:"academic_period"`
	DatasetSHA256    string                    `json:"dataset_sha256"`
	CalendarSHA256   string                    `json:"calendar_sha256"`
	Sources          map[string]sourceEvidence `json:"sources"`
	VUCGroups        []string                  `json:"vuc_group_keys"`
	ExternalTeachers []string                  `json:"external_teacher_keys"`
	Historical       *historyEvidence          `json:"historical,omitempty"`
	Surplus          *surplusEvidence          `json:"surplus_review,omitempty"`
}

type sourceEvidence struct {
	Total          int64 `json:"total_rows"`
	Imported       int64 `json:"imported_rows"`
	Excluded       int64 `json:"reviewed_excluded_rows"`
	Unresolved     int64 `json:"unresolved_rows"`
	Reviewed       bool  `json:"reviewed"`
	EmptyConfirmed bool  `json:"empty_confirmed"`
}

type historyEvidence struct {
	SourceID           int64 `json:"source_id"`
	SameAcademicPeriod bool  `json:"same_academic_period"`
}

type surplusEvidence struct {
	VersionIDs []int64 `json:"version_ids"`
	Hours      []int   `json:"surplus_hours"`
	Reviewed   bool    `json:"reviewed"`
}

type report struct {
	Version            int                     `json:"version"`
	Ready              bool                    `json:"ready"`
	Blocking           []string                `json:"blocking"`
	Warnings           []string                `json:"warnings"`
	Info               []string                `json:"info"`
	SourceEvidence     map[string]sourceCounts `json:"source_counts,omitempty"`
	ReconciliationOpen *int                    `json:"unresolved_reconciliation_findings,omitempty"`
	GroupsWithVUCDay   int                     `json:"reviewed_vuc_groups"`
	ExternalTeachers   int                     `json:"reviewed_external_teachers"`
	Layers             []layerReport           `json:"layers,omitempty"`
	Changes            []layerChanges          `json:"layer_changes,omitempty"`
	Historical         *historicalReport       `json:"historical_comparison,omitempty"`
}

type sourceCounts struct {
	Total      int64 `json:"total_rows"`
	Imported   int64 `json:"imported_rows"`
	Excluded   int64 `json:"reviewed_excluded_rows"`
	Unresolved int64 `json:"unresolved_rows"`
}

var requiredSources = []string{
	"workload", "rooms", "calendars", "vuc", "external_windows",
	"part_time", "employment", "council", "pe", "military", "history", "pe_semester_6", "advisory",
}

func main() { os.Exit(commandExitCode()) }

func commandExitCode() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("semester-audit", flag.ContinueOnError)
	input := flags.String("input", "", "private prepared directory containing data, calendar and reviewed evidence")
	output := flags.String("output", "", "new report filename in a private directory outside Git")
	scenario := flags.Int64("scenario", 0, "scenario in the frozen local candidate copy")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *input == "" || *output == "" || *scenario <= 0 {
		return errors.New("provide -input, -output and -scenario")
	}
	in, err := privateDir(*input)
	if err != nil {
		return errors.New("input directory must be private and outside Git")
	}
	out, err := privateDir(filepath.Dir(*output))
	if err != nil || filepath.Base(*output) == "." || filepath.Base(*output) == ".." {
		return errors.New("report directory must be private and outside Git")
	}
	target := filepath.Join(out, filepath.Base(*output))
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return errors.New("report filename must not already exist")
	}
	r := report{Version: 1, Blocking: []string{}, Warnings: []string{}, Info: []string{
		"read_only_frozen_candidate", "no_approval_or_preview_switch", "source_counts_are_reviewed_evidence",
	}}
	var e evidence
	var portable seed.PortableDataset
	var cal engine.SemesterConfig
	var findings []json.RawMessage
	evidenceOK := readJSON(in, "acceptance-evidence.json", &e) != nil && e.Version == 1
	portableHash := readJSON(in, "dataset.json", &portable)
	calendarHash := readJSON(in, "calendar.json", &cal)
	if !evidenceOK {
		r.block("reviewed_evidence_missing_or_invalid")
	}
	if portableHash != nil {
		if _, err := portable.ToDataset(); err != nil {
			r.block("prepared_dataset_missing_or_invalid")
		}
	}
	if portableHash == nil {
		r.block("prepared_dataset_missing_or_invalid")
	}
	if calendarHash == nil {
		r.block("prepared_calendar_missing_or_invalid")
	}
	if readJSON(in, "reconciliation.json", &findings) == nil || findings == nil {
		r.block("reconciliation_report_missing_or_invalid")
	} else {
		count := len(findings)
		r.ReconciliationOpen = &count
		if count != 0 {
			r.block("unresolved_reconciliation_findings")
		}
	}
	if evidenceOK {
		if hex.EncodeToString(portableHash) != e.DatasetSHA256 || hex.EncodeToString(calendarHash) != e.CalendarSHA256 {
			r.block("review_not_bound_to_prepared_inputs")
		}
		r.inspectSources(e.Sources)
	}
	if portableHash != nil && evidenceOK {
		r.inspectRequirements(portable, e)
	}
	// Collect candidate metrics even if evidence is missing: the report must
	// distinguish an otherwise useful diagnostic from a verifiable approval.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := r.inspectCandidate(ctx, *scenario, e, portable, cal); err != nil {
		// Detailed SQL/parse errors can contain private values. Only report
		// machine-readable, fixed diagnostic codes, never error strings.
		r.block(err.Error())
	}
	slices.Sort(r.Blocking)
	slices.Sort(r.Warnings)
	slices.Sort(r.Info)
	r.Ready = len(r.Blocking) == 0
	if err := saveReport(target, r); err != nil {
		return errors.New("could not write new redacted acceptance report")
	}
	if !r.Ready {
		return errors.New("candidate not ready; see the redacted local acceptance report")
	}
	return nil
}

func (r *report) block(code string) {
	if !slices.Contains(r.Blocking, code) {
		r.Blocking = append(r.Blocking, code)
	}
}

func (r *report) warn(code string) {
	if !slices.Contains(r.Warnings, code) {
		r.Warnings = append(r.Warnings, code)
	}
}

func privateDir(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return "", errors.New("directory is not private")
	}
	for ancestor := path; ; ancestor = filepath.Dir(ancestor) {
		if _, err := os.Lstat(filepath.Join(ancestor, ".git")); !errors.Is(err, os.ErrNotExist) {
			return "", errors.New("directory is in Git or cannot be verified")
		}
		if filepath.Dir(ancestor) == ancestor {
			return path, nil
		}
	}
}

func readJSON(dir, name string, value any) (digest []byte) {
	const maxBytes = 128 << 20
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return nil
	}
	defer func() {
		if err := f.Close(); err != nil {
			digest = nil
		}
	}()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(raw) > maxBytes {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || decoder.Decode(new(any)) != io.EOF {
		return nil
	}
	sum := sha256.Sum256(raw)
	return sum[:]
}

func saveReport(target string, r report) (resultErr error) {
	f, err := os.CreateTemp(filepath.Dir(target), ".semester-audit-*")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.Remove(f.Name()); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("remove temporary audit report: %w", err))
		}
	}()
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(r); err != nil {
		return errors.Join(err, f.Close())
	}
	if err := f.Close(); err != nil {
		return err
	}
	// Atomic and no replacement of prior reports or symlinks.
	return os.Link(f.Name(), target)
}

func (r *report) inspectSources(input map[string]sourceEvidence) {
	r.SourceEvidence = make(map[string]sourceCounts, len(requiredSources))
	for _, role := range requiredSources {
		row, ok := input[role]
		if !ok {
			r.block("source_evidence_missing:" + role)
			continue
		}
		r.SourceEvidence[role] = sourceCounts{row.Total, row.Imported, row.Excluded, row.Unresolved}
		if !row.Reviewed || row.Total < 0 || row.Imported < 0 || row.Excluded < 0 || row.Unresolved != 0 ||
			row.Imported > row.Total || row.Excluded != row.Total-row.Imported ||
			(row.Total == 0) != row.EmptyConfirmed ||
			((role == "workload" || role == "rooms" || role == "calendars") && row.Imported == 0) {
			r.block("unreconciled_source:" + role)
		}
	}
	if len(input) > len(r.SourceEvidence) {
		r.block("unknown_source_evidence_role")
	}
}

func (r *report) inspectRequirements(p seed.PortableDataset, e evidence) {
	if !p.ExactWeeks || p.SemesterWeeks <= 0 {
		r.block("prepared_dataset_without_exact_weeks")
	}
	if e.VUCGroups == nil || e.ExternalTeachers == nil {
		r.block("vuc_or_external_scope_not_reviewed")
	}
	groupDays := map[string]string{}
	for _, g := range p.Groups {
		if g.VUCDay != "" {
			groupDays[g.Key] = g.VUCDay
		}
	}
	vucSet := map[string]bool{}
	for _, key := range e.VUCGroups {
		if key == "" || vucSet[key] || groupDays[key] == "" {
			r.block("group_vuc_day_evidence_mismatch")
		}
		vucSet[key] = true
	}
	if len(groupDays) != len(vucSet) {
		r.block("group_vuc_day_evidence_mismatch")
	}
	r.GroupsWithVUCDay = len(groupDays)

	external := map[string]map[[2]int]bool{}
	for _, block := range p.ExternalTeacherBlocks {
		if external[block.Teacher] == nil {
			external[block.Teacher] = map[[2]int]bool{}
		}
		slot := [2]int{block.Day, block.Period}
		if external[block.Teacher][slot] {
			r.block("external_window_evidence_mismatch")
		}
		external[block.Teacher][slot] = true
	}
	teacherSet := map[string]bool{}
	for _, key := range e.ExternalTeachers {
		if key == "" || teacherSet[key] || len(external[key]) == 0 {
			r.block("external_window_evidence_mismatch")
		}
		teacherSet[key] = true
	}
	if len(external) != len(teacherSet) {
		r.block("external_window_evidence_mismatch")
	}
	r.ExternalTeachers = len(external)
	if (e.Sources["vuc"].Imported == 0) != (len(groupDays) == 0) || (e.Sources["external_windows"].Imported == 0) != (len(external) == 0) {
		r.block("vuc_or_external_source_counts_contradict_scope")
	}
}

var candidateDBName = regexp.MustCompile(`^tt_audit_[a-z0-9_]{1,48}$`)

func candidateConfig(raw string) (*pgx.ConnConfig, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || !loopback(u.Hostname()) ||
		u.Opaque != "" || u.Fragment != "" || !candidateDBName.MatchString(filepath.Base(u.Path)) ||
		u.Path != "/"+filepath.Base(u.Path) || u.User == nil || u.User.Username() == "" || u.Port() == "" {
		return nil, errors.New("isolated_candidate_dsn_required")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("isolated_candidate_dsn_required")
	}
	for key, values := range query {
		if (key != "sslmode" && key != "connect_timeout") || len(values) != 1 {
			return nil, errors.New("isolated_candidate_dsn_required")
		}
	}
	config, err := pgx.ParseConfig(u.String())
	if err != nil || !loopback(config.Host) || config.Database != filepath.Base(u.Path) || config.User != u.User.Username() {
		return nil, errors.New("isolated_candidate_dsn_required")
	}
	for _, fallback := range config.Fallbacks {
		if fallback.Host != config.Host || fallback.Port != config.Port {
			return nil, errors.New("isolated_candidate_dsn_required")
		}
	}
	config.RuntimeParams = map[string]string{"default_transaction_read_only": "on", "application_name": "timetable-semester-audit"}
	config.ConnectTimeout = min(config.ConnectTimeout, 10*time.Second)
	if config.ConnectTimeout <= 0 {
		config.ConnectTimeout = 10 * time.Second
	}
	return config, nil
}

func loopback(host string) bool {
	// Numeric addresses only: avoid hosts-file/DNS aliases for this verifier.
	return host == "127.0.0.1" || host == "::1"
}

func (r *report) inspectCandidate(ctx context.Context, scenario int64, e evidence, portable seed.PortableDataset, cal engine.SemesterConfig) error {
	cfg, err := candidateConfig(os.Getenv("TIMETABLE_AUDIT_DATABASE_URL"))
	if err != nil {
		return err
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return errors.New("cannot_connect_to_isolated_candidate")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = conn.Close(cleanup)
	}()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return errors.New("cannot_open_read_only_snapshot")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	var readOnly string
	if err := tx.QueryRow(ctx, "SHOW transaction_read_only").Scan(&readOnly); err != nil || readOnly != "on" {
		return errors.New("cannot_confirm_read_only_snapshot")
	}
	var dataset, final int64
	var period, current string
	if err := tx.QueryRow(ctx, `SELECT sc.dataset_version_id, ap.label, state.current_layer, state.current_version_id
		FROM planning_scenarios sc JOIN planning_layer_state state ON state.scenario_id=sc.id
		JOIN dataset_versions d ON d.id=sc.dataset_version_id JOIN academic_periods ap ON ap.id=d.academic_period_id
		WHERE sc.id=$1 AND state.active_job_id IS NULL`, scenario).Scan(&dataset, &period, &current, &final); err != nil {
		return errors.New("frozen_candidate_scenario_missing")
	}
	if current != "complete" {
		r.block("candidate_layers_not_finalized")
	}
	if e.AcademicPeriod == "" || period != e.AcademicPeriod {
		r.block("academic_period_mismatch")
	}
	q := db.New(tx)
	var active pgtype.Int8
	if err := tx.QueryRow(ctx, "SELECT dataset_version_id FROM active_dataset WHERE singleton").Scan(&active); err != nil {
		return errors.New("candidate_dataset_pointer_unreadable")
	}
	var savedSource seed.PortableDataset
	raw, sourceErr := q.GetDatasetDocument(ctx, db.GetDatasetDocumentParams{DatasetVersionID: dataset, Kind: "portable_dataset"})
	if sourceErr != nil || json.Unmarshal(raw, &savedSource) != nil || !samePortable(savedSource, portable) {
		r.block("candidate_not_bound_to_reviewed_dataset")
	}
	versions, err := layerChain(ctx, tx, scenario, final)
	if err != nil {
		return err
	}
	return r.checkLayers(ctx, tx, q, active, dataset, versions, e, portable, cal)
}

func samePortable(a, b seed.PortableDataset) bool {
	// StageVersion marshals the typed source, omitting optional empty slices.
	// Use the same typed form instead of requiring identical JSON syntax.
	x, e1 := json.Marshal(a)
	y, e2 := json.Marshal(b)
	return e1 == nil && e2 == nil && bytes.Equal(x, y)
}
