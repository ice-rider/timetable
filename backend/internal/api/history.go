package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/history/matching"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/historical"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/ttx"
	"github.com/jackc/pgx/v5"
)

type historyUpload struct {
	Name          string                `json:"name"`
	SourceVersion string                `json:"source_version"`
	Entries       []matching.Historical `json:"entries"`
}

func (s *server) registerHistory() {
	s.handle("POST /api/history/import", auth.Require(auth.RoleAdmin)(s.withStore(http.HandlerFunc(s.importHistory))))
	s.handle("POST /api/history/workbook", auth.Require(auth.RoleAdmin)(s.withStore(http.HandlerFunc(s.importHistoryWorkbook))))
	s.handle("GET /api/history/sources", auth.Require()(s.withStore(http.HandlerFunc(s.listHistorySources))))
	s.handle("GET /api/history/sources/{id}/matches", auth.Require()(s.withStore(http.HandlerFunc(s.listHistoryMatches))))
	s.handle("GET /api/history/matches/{id}", auth.Require()(s.withStore(http.HandlerFunc(s.getHistoryMatch))))
	s.handle("PUT /api/history/matches/{id}", auth.Require(auth.RoleAdmin)(s.withStore(http.HandlerFunc(s.updateHistoryMatch))))
}

func (s *server) importHistoryWorkbook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "expected multipart form fields file, name, source_version")
		return
	}
	name, version := strings.TrimSpace(r.FormValue("name")), strings.TrimSpace(r.FormValue("source_version"))
	if name == "" || version == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "name and source_version are required")
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "file is required")
		return
	}
	data, err := io.ReadAll(f)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "cannot read workbook")
		return
	}
	wb, err := sheet.Read(data)
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "unsupported historical workbook")
		return
	}
	result := historical.Inspect(wb)
	if len(result.Entries) == 0 {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "workbook contains no supported historical rows")
		return
	}
	entries := make([]matching.Historical, 0, len(result.Entries))
	formats := make(map[string]string, len(result.Sheets))
	for _, report := range result.Sheets {
		formats[report.Sheet] = string(report.Format)
	}
	for _, entry := range result.Entries {
		ref := entry.Ref
		refs := entry.Refs
		if len(refs) == 0 {
			refs = []ttx.Ref{ref}
		}
		sourceRefs := make([]matching.SourceRef, 0, len(refs))
		for _, sourceRef := range refs {
			if sourceRef.Sheet == "" || sourceRef.Row < 1 {
				httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "a parsed workbook row has no valid source reference")
				return
			}
			sourceRefs = append(sourceRefs, matching.SourceRef{Sheet: sourceRef.Sheet, Row: sourceRef.Row, Column: sourceRef.Col})
		}
		if len(sourceRefs) > 0 {
			ref = entry.Ref
			if ref.Sheet == "" || ref.Row < 1 {
				ref = refs[0]
			}
		}
		groupNames := uniqueHistoryNames(entry.Groups)
		groups := strings.Join(groupNames, ";")
		audience := strings.Join(entry.Audience, ";")
		if audience == "" {
			audience = groups
		}
		historyEntry := matching.Historical{
			Format: formats[entry.Ref.Sheet], Date: entry.Date, DateLabel: entry.DateLabel,
			WeekLabel: entry.WeekLabel, Parity: entry.Parity,
			Group: groups, Audience: audience, Discipline: entry.Discipline,
			Kind: entry.Kind, Teachers: entry.Teachers, Room: entry.Room, Day: entry.Day, Period: entry.Period, StartTime: entry.StartTime, EndTime: entry.EndTime,
			SourceRef:  matching.SourceRef{Sheet: ref.Sheet, Row: ref.Row, Column: ref.Col},
			SourceRefs: sourceRefs,
		}
		historyEntry.ID = historyEntryID(version, historyEntry, entry)
		entries = append(entries, historyEntry)
	}
	in := historyUpload{Name: name, SourceVersion: version, Entries: entries}
	s.persistHistory(w, r, in, result)
}

func uniqueHistoryNames(names []string) []string {
	seen := make(map[string]struct{}, len(names))
	unique := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		key := strings.ToLower(strings.Join(strings.Fields(name), " "))
		if key == "" {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, name)
	}
	return unique
}

func historyEntryID(version string, entry matching.Historical, observation historical.Entry) string {
	refs := append([]matching.SourceRef(nil), entry.SourceRefs...)
	slices.SortFunc(refs, func(a, b matching.SourceRef) int {
		if a.Sheet != b.Sheet {
			return strings.Compare(a.Sheet, b.Sheet)
		}
		if a.Row != b.Row {
			return a.Row - b.Row
		}
		return strings.Compare(a.Column, b.Column)
	})
	primary := entry.SourceRef
	if len(refs) > 0 {
		primary = refs[0]
	}
	date := ""
	if observation.Date != nil {
		date = observation.Date.UTC().Format(time.RFC3339Nano)
	}
	normalized := func(values []string) []string {
		out := make([]string, 0, len(values))
		for _, value := range values {
			out = append(out, strings.ToLower(strings.Join(strings.Fields(value), " ")))
		}
		slices.Sort(out)
		return out
	}
	identity, _ := json.Marshal(struct {
		Refs       []matching.SourceRef `json:"refs"`
		Group      string               `json:"group"`
		Audience   string               `json:"audience"`
		Discipline string               `json:"discipline"`
		Kind       string               `json:"kind"`
		Teachers   []string             `json:"teachers"`
		Room       string               `json:"room"`
		DateLabel  string               `json:"date_label"`
		Date       string               `json:"date"`
		WeekLabel  string               `json:"week_label"`
		Parity     string               `json:"parity"`
		Day        string               `json:"day"`
		Period     int                  `json:"period"`
		StartTime  string               `json:"start_time"`
		EndTime    string               `json:"end_time"`
	}{refs, strings.ToLower(strings.Join(strings.Fields(entry.Group), " ")), strings.ToLower(strings.Join(strings.Fields(entry.Audience), " ")), strings.ToLower(strings.Join(strings.Fields(entry.Discipline), " ")), strings.ToLower(strings.Join(strings.Fields(entry.Kind), " ")), normalized(entry.Teachers), strings.ToLower(strings.Join(strings.Fields(entry.Room), " ")), observation.DateLabel, date, observation.WeekLabel, observation.Parity, observation.Day, observation.Period, observation.StartTime, observation.EndTime})
	digest := sha256.Sum256(identity)
	return fmt.Sprintf("%s:%s:%d:%s:%x", version, primary.Sheet, primary.Row, primary.Column, digest[:8])
}

func (s *server) importHistory(w http.ResponseWriter, r *http.Request) {
	var in historyUpload
	if err := httpx.DecodeJSON(w, r, &in, 20<<20); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if in.Name == "" || in.SourceVersion == "" || len(in.Entries) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "name, source_version, and entries are required")
		return
	}
	s.persistHistory(w, r, in, nil)
}

func (s *server) persistHistory(w http.ResponseWriter, r *http.Request, in historyUpload, report any) {
	problem, version, err := s.store.LoadActiveProblem(r.Context())
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	if !version.Valid {
		httpx.WriteError(w, http.StatusConflict, "dataset_unavailable", "there is no active dataset to match against")
		return
	}
	activities := matching.ActivitiesFromProblem(problem)
	proposals := make([][]matching.Proposal, len(in.Entries))
	for i, entry := range in.Entries {
		proposals[i] = matching.Propose(entry, activities)
	}

	tx, err := s.store.Pool().Begin(r.Context())
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	active, err := activeDatasetForShare(r.Context(), tx)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	if active != version.Int64 {
		httpx.WriteError(w, http.StatusConflict, "dataset_changed", "active dataset changed while history matches were being prepared; retry the import")
		return
	}
	var sourceID int64
	err = tx.QueryRow(r.Context(), `INSERT INTO historical_sources(name,source_version,dataset_version_id)
		VALUES($1,$2,$3) ON CONFLICT(name,source_version) DO UPDATE SET dataset_version_id=EXCLUDED.dataset_version_id RETURNING id`, in.Name, in.SourceVersion, active).Scan(&sourceID)
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	// A later source version invalidates decisions made against the older
	// observations while keeping their provenance available for review.
	_, err = tx.Exec(r.Context(), `UPDATE historical_matches m SET
		state=CASE WHEN m.state='confirmed' THEN 'stale' ELSE 'proposed' END,
		updated_at=now()
		FROM historical_sources hs WHERE m.source_id=hs.id AND hs.name=$1 AND hs.id<>$2 AND hs.source_version<>$3`, in.Name, sourceID, in.SourceVersion)
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	for i, entry := range in.Entries {
		proposal := proposals[i][0]
		activityID := nullableActivity(proposal.ActivityID)
		data, err := json.Marshal(entry)
		if err != nil {
			s.writeError(w, err, opWrite)
			return
		}
		provenance, err := json.Marshal(map[string]any{
			"source": "workbook_or_import", "source_version": in.SourceVersion,
			"source_ref": entry.SourceRef, "source_refs": entry.SourceRefs,
		})
		if err != nil {
			s.writeError(w, err, opWrite)
			return
		}
		_, err = tx.Exec(r.Context(), `INSERT INTO historical_matches
			(source_id,historical_id,historical,activity_id,state,confidence,manual,dataset_version_id,provenance)
			VALUES($1,$2,$3,$4,$5,$6,false,$7,$8)
			ON CONFLICT(source_id,historical_id) DO UPDATE SET historical=EXCLUDED.historical,
			activity_id=EXCLUDED.activity_id,state=EXCLUDED.state,confidence=EXCLUDED.confidence,
			manual=false,dataset_version_id=EXCLUDED.dataset_version_id,provenance=EXCLUDED.provenance,updated_at=now()
			WHERE historical_matches.historical IS DISTINCT FROM EXCLUDED.historical
			OR historical_matches.dataset_version_id IS DISTINCT FROM EXCLUDED.dataset_version_id`,
			sourceID, entry.ID, data, activityID, string(proposal.State), proposal.Confidence, active, provenance)
		if err != nil {
			s.writeError(w, err, opWrite)
			return
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"source_id": sourceID, "dataset_version_id": active, "entries": len(in.Entries), "report": report})
}

func activeDatasetForShare(ctx context.Context, tx pgx.Tx) (int64, error) {
	var active int64
	err := tx.QueryRow(ctx, `SELECT dataset_version_id FROM active_dataset WHERE singleton FOR SHARE`).Scan(&active)
	return active, err
}

func nullableActivity(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

func (s *server) listHistorySources(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.Pool().Query(r.Context(), `SELECT id,name,source_version,dataset_version_id,created_at FROM historical_sources ORDER BY id DESC`)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	defer rows.Close()
	type row struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Version string `json:"source_version"`
		Dataset int64  `json:"dataset_version_id"`
		Created any    `json:"created_at"`
	}
	out := []row{}
	for rows.Next() {
		var v row
		if err = rows.Scan(&v.ID, &v.Name, &v.Version, &v.Dataset, &v.Created); err != nil {
			break
		}
		out = append(out, v)
	}
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *server) listHistoryMatches(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid source id")
		return
	}
	problem, _, err := s.store.LoadActiveProblem(r.Context())
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	activities := matching.ActivitiesFromProblem(problem)
	rows, err := s.store.Pool().Query(r.Context(), `SELECT id,historical_id,historical,activity_id,state,confidence,manual,dataset_version_id,provenance FROM historical_matches WHERE source_id=$1 ORDER BY id`, id)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var mid, version int64
		var historicalID, state string
		var historicalData, provenance json.RawMessage
		var activityID *string
		var confidence float64
		var manual bool
		if err = rows.Scan(&mid, &historicalID, &historicalData, &activityID, &state, &confidence, &manual, &version, &provenance); err != nil {
			break
		}
		match, decodeErr := historyMatchResponse(mid, historicalID, historicalData, activityID, state, confidence, manual, version, provenance, activities)
		if decodeErr != nil {
			err = decodeErr
			break
		}
		out = append(out, match)
	}
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *server) getHistoryMatch(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid match id")
		return
	}
	var historicalID, state string
	var historicalData, provenance json.RawMessage
	var activityID *string
	var confidence float64
	var manual bool
	var version int64
	err = s.store.Pool().QueryRow(r.Context(), `SELECT historical_id,historical,activity_id,state,confidence,manual,dataset_version_id,provenance FROM historical_matches WHERE id=$1`, id).Scan(&historicalID, &historicalData, &activityID, &state, &confidence, &manual, &version, &provenance)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "history match not found")
		return
	}
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	problem, _, err := s.store.LoadActiveProblem(r.Context())
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	match, err := historyMatchResponse(id, historicalID, historicalData, activityID, state, confidence, manual, version, provenance, matching.ActivitiesFromProblem(problem))
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, match)
}

func historyMatchResponse(id int64, historicalID string, historicalData json.RawMessage, activityID *string, state string, confidence float64, manual bool, version int64, provenance json.RawMessage, activities []matching.Activity) (map[string]any, error) {
	var historicalEntry matching.Historical
	if err := json.Unmarshal(historicalData, &historicalEntry); err != nil {
		return nil, fmt.Errorf("decode historical match %d: %w", id, err)
	}
	candidates := matching.CandidateActivities(historicalEntry, activities)
	return map[string]any{
		"id": id, "historical_id": historicalID, "historical": historicalData,
		"activity_id": activityID, "state": state, "confidence": confidence,
		"manual": manual, "dataset_version_id": version, "provenance": provenance,
		"candidates": candidates,
	}, nil
}

func (s *server) updateHistoryMatch(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "invalid match id")
		return
	}
	var in struct {
		State      string  `json:"state"`
		ActivityID *string `json:"activity_id"`
	}
	if err = httpx.DecodeJSON(w, r, &in, 4096); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if in.State != string(matching.Confirmed) && in.State != string(matching.Unmatched) {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "state must be confirmed or unmatched")
		return
	}
	if in.State == string(matching.Confirmed) && (in.ActivityID == nil || strings.TrimSpace(*in.ActivityID) == "") {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "activity_id is required for confirmation")
		return
	}
	problem, version, err := s.store.LoadActiveProblem(r.Context())
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	if !version.Valid {
		httpx.WriteError(w, http.StatusConflict, "dataset_unavailable", "there is no active dataset")
		return
	}
	activities := matching.ActivitiesFromProblem(problem)
	if in.ActivityID != nil {
		trimmedActivityID := strings.TrimSpace(*in.ActivityID)
		in.ActivityID = &trimmedActivityID
	}
	if in.State == string(matching.Unmatched) {
		in.ActivityID = nil
	}
	tx, err := s.store.Pool().Begin(r.Context())
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	active, err := activeDatasetForShare(r.Context(), tx)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	if active != version.Int64 {
		httpx.WriteError(w, http.StatusConflict, "dataset_changed", "active dataset changed while the decision was being prepared; retry")
		return
	}
	var historicalData json.RawMessage
	err = tx.QueryRow(r.Context(), `SELECT historical FROM historical_matches WHERE id=$1 FOR UPDATE`, id).Scan(&historicalData)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "history match not found")
		return
	}
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	if in.State == string(matching.Confirmed) {
		var historicalEntry matching.Historical
		if err = json.Unmarshal(historicalData, &historicalEntry); err != nil {
			s.writeError(w, err, opRead)
			return
		}
		if !containsActivity(matching.CandidateActivities(historicalEntry, activities), *in.ActivityID) {
			httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "activity_id is not a valid candidate for this historical entry")
			return
		}
	}
	ct, err := tx.Exec(r.Context(), `UPDATE historical_matches SET state=$1,activity_id=$2,manual=true,dataset_version_id=$3,updated_at=now() WHERE id=$4`, in.State, in.ActivityID, active, id)
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	if ct.RowsAffected() == 0 {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "history match not found")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"id": id, "state": in.State, "activity_id": in.ActivityID, "dataset_version_id": active, "manual": true})
}

func containsActivity(activities []matching.Activity, id string) bool {
	for _, activity := range activities {
		if activity.ID == id {
			return true
		}
	}
	return false
}
