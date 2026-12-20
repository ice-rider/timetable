package main

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/employment"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
)

type manifest struct {
	Dataset     string                        `json:"dataset"`
	Calendar    engine.SemesterConfig         `json:"calendar"`
	Sources     []workbookSource              `json:"sources"`
	FixedItems  []seed.PortableCurriculumItem `json:"fixed_items,omitempty"`
	Disciplines []seed.PortableDiscipline     `json:"disciplines,omitempty"`
}

type workbookSource struct {
	Role           string                    `json:"role"`
	File           string                    `json:"file,omitempty"`
	Sheet          string                    `json:"sheet,omitempty"`
	FirstRow       int                       `json:"first_row,omitempty"`
	LastRow        int                       `json:"last_row,omitempty"`
	Columns        map[string]string         `json:"columns,omitempty"`
	Defaults       map[string]string         `json:"defaults,omitempty"`
	Overrides      map[int]map[string]string `json:"overrides,omitempty"`
	Rows           []map[string]string       `json:"rows,omitempty"`
	EmptyConfirmed bool                      `json:"empty_confirmed,omitempty"`
}

type sourceRef struct {
	File  string `json:"file,omitempty"`
	Sheet string `json:"sheet,omitempty"`
	Row   int    `json:"row,omitempty"`
	Role  string `json:"role"`
}

type finding struct {
	Source  sourceRef  `json:"source"`
	Code    string     `json:"code"`
	Value   string     `json:"value,omitempty"`
	Related *sourceRef `json:"related,omitempty"`
}

type rateInput struct {
	rate float64
	ref  sourceRef
}

type employmentInput struct {
	teacher domain.TeacherID
	record  employment.Record
	ref     sourceRef
}

type reconciliation struct {
	dataset    *seed.PortableDataset
	calendar   *engine.SemesterConfig
	issues     []finding
	rooms      map[string]sourceRef
	rates      map[domain.TeacherID]rateInput
	employment []employmentInput
	fixed      map[string]map[int]bool
}

var requiredSources = []string{"rooms", "part_time", "employment", "council", "pe", "military", "history", "pe_semester_6", "advisory"}

func prepare(args []string) error {
	flags := flag.NewFlagSet("semester prepare", flag.ContinueOnError)
	input := flags.String("manifest", "", "private source manifest")
	output := flags.String("output", "", "private output directory outside any Git worktree")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *input == "" || *output == "" {
		return errors.New("provide -manifest and -output")
	}
	if err := os.MkdirAll(*output, 0700); err != nil {
		return errors.New("cannot create output directory")
	}
	target, err := filepath.EvalSymlinks(*output)
	if err != nil {
		return errors.New("cannot resolve output directory")
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return errors.New("cannot resolve output directory")
	}
	for path := target; ; path = filepath.Dir(path) {
		if _, err := os.Lstat(filepath.Join(path, ".git")); !os.IsNotExist(err) {
			return errors.New("reconciliation output must be outside Git")
		}
		if filepath.Dir(path) == path {
			break
		}
	}
	var m manifest
	if err := decodeLocal(*input, &m); err != nil {
		return errors.New("cannot read private manifest")
	}
	m.Calendar.Rules = slices.Clone(m.Calendar.Rules)
	r := reconciliation{dataset: new(seed.PortableDataset), calendar: &m.Calendar, issues: []finding{},
		rooms: map[string]sourceRef{}, rates: map[domain.TeacherID]rateInput{}, fixed: map[string]map[int]bool{}}
	root := filepath.Dir(*input)
	if err := decodeLocal(relativePath(root, m.Dataset), r.dataset); err != nil {
		return errors.New("cannot read private reference dataset")
	}
	r.dataset.CurriculumItems = append(r.dataset.CurriculumItems, m.FixedItems...)
	r.dataset.Disciplines = append(r.dataset.Disciplines, m.Disciplines...)
	r.dataset.SemesterWeeks = len(r.calendar.Weeks)
	r.dataset.ExactWeeks = true

	provided := map[string]bool{}
	ordered := slices.Clone(m.Sources)
	slices.SortStableFunc(ordered, func(a, b workbookSource) int {
		if (a.Role == "rooms") == (b.Role == "rooms") {
			return 0
		}
		if a.Role == "rooms" {
			return -1
		}
		return 1
	})
	for _, src := range ordered {
		if !slices.Contains(requiredSources, src.Role) && !slices.Contains([]string{"availability", "exception", "masters", "employment"}, src.Role) {
			r.note(sourceRef{Role: src.Role}, "unknown_source_role", "", nil)
			continue
		}
		rows, err := src.read(root)
		if err != nil {
			r.note(sourceRef{File: src.File, Sheet: src.Sheet, Role: src.Role}, "cannot_read_source", err.Error(), nil)
			continue
		}
		if len(rows) > 0 || src.EmptyConfirmed {
			provided[src.Role] = true
		}
		for _, row := range rows {
			r.apply(row.ref, row.values)
		}
	}
	r.applyEmploymentRules()
	for _, role := range requiredSources {
		if !provided[role] {
			r.note(sourceRef{Role: role}, "source_missing", "", nil)
		}
	}
	for _, role := range []string{"pe_semester_6", "advisory"} {
		if len(r.fixed[role]) == 0 {
			r.note(sourceRef{Role: role}, "fixed_event_missing", "", nil)
		}
	}
	for item := range r.fixed["pe_semester_6"] {
		if r.fixed["advisory"][item] || r.fixed["pe"][item] {
			r.note(sourceRef{Role: "pe_semester_6"}, "fixed_event_must_be_separate", strconv.Itoa(item), nil)
		}
	}
	for item := range r.fixed["advisory"] {
		if r.fixed["pe"][item] {
			r.note(sourceRef{Role: "advisory"}, "fixed_event_must_be_separate", strconv.Itoa(item), nil)
		}
	}
	if m.Calendar.FirstCycle != "A" && m.Calendar.FirstCycle != "B" || !slices.IsSorted(m.Calendar.Weeks) ||
		len(m.Calendar.Weeks) == 0 || slices.ContainsFunc(m.Calendar.Weeks, func(w int) bool { return w < 1 || w > 52 }) ||
		len(slices.Compact(slices.Clone(m.Calendar.Weeks))) != len(m.Calendar.Weeks) {
		r.note(sourceRef{Role: "calendar"}, "calendar_requires_review", "", nil)
	}
	roomKeys := map[string]bool{}
	for _, room := range r.dataset.Rooms {
		roomKeys[room.Key] = true
	}
	r.dataset.RoomAvail = slices.DeleteFunc(r.dataset.RoomAvail, func(a seed.PortableRoomAvailability) bool { return !roomKeys[a.Room] })
	if _, err := r.dataset.ToDataset(); err != nil {
		r.note(sourceRef{Role: "dataset"}, "dataset_validation", err.Error(), nil)
	}
	if err := saveLocal(target, "reconciliation.json", r.issues); err != nil {
		return errors.New("cannot write the reconciliation report")
	}
	if len(r.issues) != 0 {
		return errors.New("source reconciliation requires review; see the local reconciliation report")
	}
	if err := saveLocal(target, "dataset.json", r.dataset); err != nil {
		return errors.New("cannot write the prepared dataset")
	}
	return saveLocal(target, "calendar.json", r.calendar)
}

func (r *reconciliation) note(ref sourceRef, code, value string, related *sourceRef) {
	r.issues = append(r.issues, finding{ref, code, value, related})
}

type inputRow struct {
	ref    sourceRef
	values map[string]string
}

func relativePath(root, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}

func (s workbookSource) read(root string) ([]inputRow, error) {
	var out []inputRow
	add := func(row int, values map[string]string) {
		all := map[string]string{}
		for k, v := range s.Defaults {
			all[k] = v
		}
		for k, v := range values {
			if v != "" {
				all[k] = v
			}
		}
		for k, v := range s.Overrides[row] {
			all[k] = v
		}
		out = append(out, inputRow{sourceRef{s.File, s.Sheet, row, s.Role}, all})
	}
	if s.File == "" {
		for i, row := range s.Rows {
			add(i+1, row)
		}
		return out, nil
	}
	if s.FirstRow < 1 || len(s.Columns) == 0 {
		return nil, errors.New("provide the first data row and the column map")
	}
	data, err := os.ReadFile(relativePath(root, s.File))
	if err != nil {
		return nil, err
	}
	book, err := sheet.Read(data)
	if err != nil {
		return nil, err
	}
	for _, ws := range book.Sheets {
		if s.Sheet != "" && ws.Name != s.Sheet {
			continue
		}
		s.Sheet = ws.Name
		last := ws.MaxRow + 1
		if s.LastRow > 0 {
			last = min(s.LastRow, last)
		}
		for i := s.FirstRow; i <= last; i++ {
			values := map[string]string{}
			for key, column := range s.Columns {
				col := 0
				for _, letter := range strings.ToUpper(column) {
					if letter < 'A' || letter > 'Z' {
						return nil, errors.New("invalid workbook column")
					}
					col = col*26 + int(letter-'A'+1)
				}
				if col == 0 || col > 16384 {
					return nil, errors.New("invalid workbook column")
				}
				if value := ws.At(sheet.Pos{Row: i - 1, Col: col - 1}); value != "" {
					values[key] = value
				}
			}
			if len(values) > 0 || s.Overrides[i] != nil {
				add(i, values)
			}
		}
		return out, nil
	}
	return nil, errors.New("worksheet not found")
}

func normalized(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "ё", "е")
	return strings.Join(strings.Fields(strings.ReplaceAll(s, ".", " ")), " ")
}

func resolve[T any](rows []T, value string, keys func(T) []string) int {
	needle := normalized(value)
	id := 0
	for i, row := range rows {
		if slices.ContainsFunc(keys(row), func(key string) bool { return normalized(key) == needle }) {
			if id != 0 {
				return 0
			}
			id = i + 1
		}
	}
	return id
}

func (r *reconciliation) teacher(value string) domain.TeacherID {
	return domain.TeacherID(resolve(r.dataset.Teachers, value, func(t seed.PortableTeacher) []string { return []string{t.Key, t.FullName, t.ShortName} }))
}
func (r *reconciliation) group(value string) domain.GroupID {
	return domain.GroupID(resolve(r.dataset.Groups, value, func(g seed.PortableGroup) []string { return []string{g.Key} }))
}
func (r *reconciliation) room(value string) domain.RoomID {
	return domain.RoomID(resolve(r.dataset.Rooms, value, func(room seed.PortableRoom) []string { return []string{room.Key, room.Name} }))
}

func (r *reconciliation) apply(ref sourceRef, v map[string]string) {
	if ref.Role == "rooms" {
		r.addRoom(ref, v)
		return
	}
	var teacher domain.TeacherID
	var group domain.GroupID
	if v["teacher"] != "" {
		teacher = r.teacher(v["teacher"])
		if teacher == 0 {
			r.note(ref, "unmatched_teacher", v["teacher"], nil)
			return
		}
	}
	if v["group"] != "" {
		group = r.group(v["group"])
		if group == 0 {
			r.note(ref, "unmatched_group", v["group"], nil)
			return
		}
	}
	switch ref.Role {
	case "employment":
		r.addEmployment(ref, v, teacher)
	case "part_time":
		rate, err := strconv.ParseFloat(strings.ReplaceAll(v["rate"], ",", "."), 64)
		if teacher == 0 || err != nil || math.IsNaN(rate) || rate <= 0 || rate > 1 {
			r.note(ref, "disputed_rate", v["rate"], nil)
			return
		}
		if previous, ok := r.rates[teacher]; ok {
			if previous.rate != rate {
				r.note(ref, "disputed_rate", v["rate"], &previous.ref)
			}
			return
		}
		r.rates[teacher] = rateInput{rate, ref}
		r.addPartTime(teacher)
	case "pe", "pe_semester_6", "advisory":
		r.addFixed(ref, v, teacher, group)
	default:
		r.addRule(ref, v, teacher, group)
	}
}

func (r *reconciliation) addEmployment(ref sourceRef, values map[string]string, teacher domain.TeacherID) {
	if teacher == 0 {
		return
	}
	if values["primary_role"] == "" {
		r.note(ref, "employment_primary_role_missing", "", nil)
		return
	}
	rate, status := employment.ParseRate(values["rate"])
	if status == "unresolved_rate" {
		r.note(ref, "disputed_rate", values["rate"], nil)
		return
	}
	if status == "dismissed" || status == "parental_leave" {
		r.note(ref, "employment_status_review", status, nil)
		return
	}
	if previous, ok := r.rates[teacher]; ok {
		if previous.rate != rate {
			r.note(ref, "disputed_rate", values["rate"], &previous.ref)
		}
		return
	}
	r.rates[teacher] = rateInput{rate: rate, ref: ref}
	category := employment.ClassifyRole(values["category"])
	if category == employment.CategoryUnknown {
		category = employment.ClassifyRole(values["primary_role"])
	}
	record := employment.Record{PrimaryRole: values["primary_role"], SecondaryRole: values["secondary_role"], Rate: rate, Status: status, Category: category}
	if status == "part_time" {
		r.addPartTime(teacher)
		return
	}
	if category == employment.CategoryUnknown {
		r.note(ref, "employment_role_review", values["primary_role"], nil)
		return
	}
	r.employment = append(r.employment, employmentInput{teacher: teacher, record: record, ref: ref})
}

func (r *reconciliation) applyEmploymentRules() {
	for _, input := range r.employment {
		// Explicit manual rules for a teacher take precedence over inferred employment windows.
		if slices.ContainsFunc(r.calendar.Rules, func(rule engine.SlotRule) bool { return rule.Teacher == input.teacher }) {
			continue
		}
		r.calendar.Rules = append(r.calendar.Rules,
			employment.AvailabilityRules(input.record, input.teacher, uint8(r.dataset.TimeGrid.Days), uint8(r.dataset.TimeGrid.PeriodsPerDay))...)
	}
}

func (r *reconciliation) addPartTime(teacher domain.TeacherID) {
	if !slices.Contains(r.calendar.PartTime, teacher) {
		r.calendar.PartTime = append(r.calendar.PartTime, teacher)
	}
}

func split(s string) []string {
	if s == "" {
		return nil
	}
	values := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' })
	for i := range values {
		values[i] = strings.TrimSpace(values[i])
	}
	return values
}

func numbers(s string, maxValue int) ([]int, error) {
	var out []int
	for _, text := range split(s) {
		v, err := strconv.Atoi(text)
		if err != nil || v < 1 || v > maxValue {
			return nil, fmt.Errorf("invalid number %q", text)
		}
		out = append(out, v)
	}
	return out, nil
}

func (r *reconciliation) addRoom(ref sourceRef, v map[string]string) {
	key, building, name, kind := v["room"], v["building"], v["name"], v["type"]
	if name == "" {
		name = key
	}
	capacity, err := strconv.Atoi(v["capacity"])
	if err != nil || capacity <= 0 {
		r.note(ref, "missing_capacity", key, nil)
		return
	}
	if key == "" || !slices.ContainsFunc(r.dataset.Buildings, func(b seed.PortableBuilding) bool { return b.Key == building }) ||
		!slices.ContainsFunc(r.dataset.RoomTypes, func(t seed.PortableRoomType) bool { return t.Code == kind }) {
		r.note(ref, "unknown_room_reference", key, nil)
		return
	}
	dedup := normalized(building) + "/" + normalized(name)
	for _, k := range []string{dedup, "key/" + normalized(key)} {
		if prior, ok := r.rooms[k]; ok {
			r.note(ref, "duplicate_room", key, &prior)
			return
		}
	}
	r.rooms[dedup], r.rooms["key/"+normalized(key)] = ref, ref
	if len(r.rooms) == 2 {
		r.dataset.Rooms = nil
		r.calendar.RoomEquipment = nil
	}
	r.dataset.Rooms = append(r.dataset.Rooms, seed.PortableRoom{Key: key, Name: name, Building: building, Type: kind, Capacity: capacity, Equipment: domain.NormalizeEquipment(split(v["equipment"]))})
	if equipment := split(v["equipment"]); len(equipment) > 0 {
		if r.calendar.RoomEquipment == nil {
			r.calendar.RoomEquipment = map[domain.RoomID][]string{}
		}
		r.calendar.RoomEquipment[domain.RoomID(len(r.dataset.Rooms))] = equipment
	}
}

func clock(s string) string {
	for _, layout := range []string{"15:04:05", "15:04"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("15:04")
		}
	}
	frac, err := strconv.ParseFloat(s, 64)
	if err == nil && frac >= 0 && frac < 1 {
		minutes := int(math.Round(frac * 1440))
		return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
	}
	return ""
}

func (r *reconciliation) addFixed(ref sourceRef, v map[string]string, teacher domain.TeacherID, group domain.GroupID) {
	item, _ := strconv.Atoi(v["item"])
	seq, _ := strconv.Atoi(v["sequence"])
	if seq == 0 {
		seq = 1
	}
	if item < 1 || item > len(r.dataset.CurriculumItems) || seq < 1 {
		r.note(ref, "fixed_event_item_missing", v["item"], nil)
		return
	}
	row := r.dataset.CurriculumItems[item-1]
	if teacher != 0 && r.dataset.Teachers[teacher-1].Key != row.Teacher ||
		group != 0 && !slices.ContainsFunc(row.Audience, func(m seed.PortableAudience) bool { return m.Group == r.dataset.Groups[group-1].Key }) {
		r.note(ref, "fixed_event_audience_or_teacher_mismatch", v["item"], nil)
		return
	}
	period, _ := strconv.Atoi(v["period"])
	fromTime := 0
	if raw := v["time"]; raw != "" {
		for _, p := range r.dataset.Periods {
			if clock(p.Start) == clock(raw) && clock(raw) != "" {
				fromTime = p.Number
				break
			}
		}
		if confirmed, _ := strconv.Atoi(v["confirmed_period"]); confirmed > 0 {
			period = confirmed
		} else if fromTime == 0 || period != 0 && period != fromTime {
			r.note(ref, "confirm_period_and_time", fmt.Sprintf("%s / %s", v["period"], raw), nil)
			return
		} else {
			period = fromTime
		}
	}
	room := r.room(v["room"])
	weeks, err := numbers(v["weeks"], 52)
	_, dayErr := domain.ParseDay(v["day"])
	if err != nil || room == 0 || period < 1 || period > r.dataset.TimeGrid.PeriodsPerDay || dayErr != nil || len(weeks) == 0 {
		r.note(ref, "invalid_fixed_event", "", nil)
		return
	}
	offset := 0
	for _, it := range r.dataset.CurriculumItems[:item-1] {
		w, b, err := seed.ProjectSemesterHours(it.SemesterHours, r.dataset.SemesterWeeks)
		if err != nil {
			r.note(ref, "invalid_semester_hours", v["item"], nil)
			return
		}
		offset += max(1, w+b)
	}
	w, b, _ := seed.ProjectSemesterHours(row.SemesterHours, r.dataset.SemesterWeeks)
	if seq > max(1, w+b) {
		r.note(ref, "invalid_fixed_event_sequence", v["sequence"], nil)
		return
	}
	lesson := domain.LessonID(offset + seq)
	if slices.ContainsFunc(r.calendar.Fixed, func(f engine.FixedLesson) bool { return f.Lesson == lesson }) {
		r.note(ref, "duplicate_fixed_event", v["item"], nil)
		return
	}
	if r.fixed[ref.Role] == nil {
		r.fixed[ref.Role] = map[int]bool{}
	}
	r.fixed[ref.Role][item] = true
	kind := "pe"
	if ref.Role == "advisory" {
		kind = "curator"
	}
	r.calendar.Fixed = append(r.calendar.Fixed, engine.FixedLesson{Kind: kind, Lesson: lesson, Day: v["day"], Period: uint8(period), Room: room, Weeks: weeks})
}

func (r *reconciliation) addRule(ref sourceRef, v map[string]string, teacher domain.TeacherID, group domain.GroupID) {
	days := split(v["days"])
	periods, err := numbers(v["periods"], 16)
	weeks, weekErr := numbers(v["weeks"], 52)
	item, _ := strconv.Atoi(v["item"])
	var room domain.RoomID
	if v["room"] != "" {
		room = r.room(v["room"])
		if room == 0 {
			r.note(ref, "unmatched_room", v["room"], nil)
			return
		}
	}
	action := v["action"]
	if action == "" {
		action = "deny"
	}
	if err != nil || weekErr != nil || item < 0 || item > len(r.dataset.CurriculumItems) ||
		(teacher == 0 && group == 0 && item == 0 && room == 0 && v["global"] != "true") ||
		!slices.Contains([]string{"allow", "deny", "exception"}, action) ||
		slices.ContainsFunc(days, func(d string) bool {
			day, err := domain.ParseDay(d)
			return err != nil || int(day) >= r.dataset.TimeGrid.Days
		}) {
		r.note(ref, "invalid_slot_rule", "", nil)
		return
	}
	if action == "exception" && v["policy"] == "" {
		r.note(ref, "exception_needs_named_policy", "", nil)
		return
	}
	rule := engine.SlotRule{Room: room, Teacher: teacher, Group: group, Item: int64(item), Days: days, Weeks: weeks, Allow: action == "allow", Exception: action == "exception", Policy: v["policy"]}
	for _, p := range periods {
		rule.Periods = append(rule.Periods, uint8(p))
	}
	r.calendar.Rules = append(r.calendar.Rules, rule)
}
