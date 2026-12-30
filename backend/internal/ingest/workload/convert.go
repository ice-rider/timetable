package workload

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

// RowReport records whether a source row was imported and which issues, if any, block replacement.
type RowReport struct {
	Sheet            string   `json:"sheet"`
	Row              int      `json:"row"`
	Status           string   `json:"status"`
	Codes            []string `json:"codes,omitempty"`
	TeacherSourceRow int      `json:"teacher_source_row,omitempty"`
	Blocking         bool     `json:"blocking,omitempty"`
}

// Result pairs the proposed dataset with row diagnostics and its eligibility for replacement.
type Result struct {
	Dataset    seed.PortableDataset `json:"dataset"`
	Rows       []RowReport          `json:"rows"`
	CanReplace bool                 `json:"can_replace"`
}

// Options maps lesson kinds to room types and department names to dataset keys.
type Options struct {
	RoomTypes      map[db.LessonKind]string
	DepartmentKeys map[string]string
}

type converter struct {
	result      Result
	options     Options
	groups      map[string]int
	teachers    map[string]bool
	disciplines map[string]bool
	divisions   map[[3]string]int
	subgroups   map[seed.PortableAudience]int
	seen        map[string]bool
}

var streamSuffix = regexp.MustCompile(`\s*\([^()]*\)\s*$`)

// Convert rebuilds the workload-dependent parts of the base dataset and reports excluded or ambiguous rows.
func Convert(wb *sheet.Workbook, base seed.PortableDataset, options Options) (Result, error) {
	rows := readRows(wb)
	if len(rows) == 0 {
		return Result{}, unsupportedWorkbook()
	}
	base.Groups = nil
	base.Subgroups = nil
	base.Teachers = nil
	base.TeacherAvail = nil
	base.ExternalTeacherBlocks = nil
	base.Disciplines = nil
	base.CurriculumItems = nil
	base.ExactWeeks = true
	c := converter{
		result:      Result{Dataset: base, Rows: make([]RowReport, 0, len(rows)), CanReplace: true},
		options:     options,
		groups:      make(map[string]int),
		teachers:    make(map[string]bool),
		disciplines: make(map[string]bool),
		divisions:   make(map[[3]string]int),
		subgroups:   make(map[seed.PortableAudience]int),
		seen:        make(map[string]bool),
	}
	var previous sourceRow
	var previousSubject string
	var teacherSource int
	for _, r := range rows {
		report := RowReport{Sheet: r.sheet, Row: r.number, Status: "excluded"}
		event := eventPattern.FindStringSubmatchIndex(r.event)
		subject := ""
		if event != nil {
			subject = strings.TrimSpace(r.event[:event[0]])
		}
		effectiveTeachers := r.teachers
		if r.teachers != "" {
			teacherSource = r.number
		} else if subject != "" && subject == previousSubject && r.sheet == previous.sheet && r.number == previous.number+1 && r.stream != "" && r.stream == previous.stream && previous.teachers != "" {
			effectiveTeachers = previous.teachers
			report.TeacherSourceRow = teacherSource
			report.Codes = append(report.Codes, "inherited_teacher")
		}
		previous = r
		previous.teachers = effectiveTeachers
		previousSubject = subject
		if code := c.add(r, subject, event, effectiveTeachers, &report); code != "" {
			report.Codes = append(report.Codes, code)
			report.Blocking = code != "outside_curriculum" && code != "duplicate"
		} else {
			report.Status = "imported"
		}
		if slices.Contains(report.Codes, "partially_unparsed_teacher") {
			report.Blocking = true
		}
		if report.Blocking {
			c.result.CanReplace = false
		}
		c.result.Rows = append(c.result.Rows, report)
	}
	totals := make(map[[2]string]int)
	for _, subgroup := range c.result.Dataset.Subgroups {
		key := [2]string{subgroup.Group, subgroup.Division}
		totals[key] += subgroup.Size
	}
	for key, total := range totals {
		group := &c.result.Dataset.Groups[c.groups[key[0]]]
		group.Size = max(group.Size, total)
	}
	if len(c.result.Dataset.CurriculumItems) == 0 {
		c.result.CanReplace = false
	}
	return c.result, nil
}

func (c *converter) add(r sourceRow, subject string, event []int, teacherText string, report *RowReport) string {
	if event == nil || subject == "" {
		return "invalid_event"
	}
	if r.event[event[2]:event[3]] != "Д" {
		return "outside_curriculum"
	}
	if r.stream == "" {
		return "missing_stream"
	}
	kind := map[string]db.LessonKind{"Л": db.LessonKindLecture, "П": db.LessonKindSeminar, "ЛБ": db.LessonKindLab}[r.kind]
	roomType := c.options.RoomTypes[kind]
	if kind == "" || roomType == "" {
		return "unsupported_lesson_kind"
	}
	hours, err := strconv.Atoi(r.hours)
	if err != nil || hours <= 0 || hours > 40*c.result.Dataset.SemesterWeeks {
		return "invalid_hours"
	}
	entries, code := parseEntries(r, event[5]-event[4])
	if code != "" {
		return code
	}
	byGroup := map[string]entry{}
	for _, e := range entries {
		e.size += byGroup[e.group].size
		byGroup[e.group] = e
	}
	stream := strings.Split(r.stream, ",")
	groups := make([]entry, 0, len(stream))
	for _, part := range stream {
		name := strings.TrimSpace(streamSuffix.ReplaceAllString(strings.TrimSpace(part), ""))
		if e, ok := byGroup[name]; ok {
			groups = append(groups, e)
			delete(byGroup, name)
		} else {
			return "unmatched_stream_group"
		}
	}
	if len(byGroup) > 0 {
		return "unmatched_stream_group"
	}
	team := teacherPattern.FindAllStringSubmatch(teacherText, -1)
	remainder := strings.Trim(teacherPattern.ReplaceAllString(teacherText, ""), " ,;/\t\r\n")
	if remainder != "" {
		report.Codes = append(report.Codes, "partially_unparsed_teacher")
	}
	if len(team) == 0 {
		return "missing_or_unparsed_teacher"
	}
	var teachers []seed.PortableTeacher
	var ids []string
	for _, t := range team {
		name := strings.Join(strings.Fields(strings.Trim(t[1], " ,;/")), " ")
		if name != "" && !slices.Contains(ids, name) {
			ids = append(ids, name)
			teachers = append(teachers, seed.PortableTeacher{Key: name, FullName: name, ShortName: name})
		}
	}
	if len(ids) == 0 {
		return "missing_or_unparsed_teacher"
	}
	metadata := strings.Split(team[0][2], ",")
	department := domain.NormalizeDepartmentAlias(metadata[len(metadata)-1])
	key := c.options.DepartmentKeys[department]
	if key == "" {
		report.Codes = append(report.Codes, "unmapped_department")
	}
	division, element := r.division, r.element
	assumedBySize := false
	if division != "" && element == "" {
		return "missing_division_element"
	}
	if division == "" && r.streamType == "ПГ" {
		division = "Неназванное деление"
		if element == "" {
			assumedBySize = true
			report.Codes = append(report.Codes, "unnamed_subgroup_assumed_by_size")
		}
	}
	fingerprintElement := element
	if assumedBySize {
		// Keep distinct source workload rows even when their subgroup identity
		// is the same. Equal subgroup sizes do not prove duplicate workload.
		fingerprintElement = r.sheet + ":" + strconv.Itoa(r.number)
		const assumption = "Временное допущение: неназванные подгруппы одной группы сопоставлены по одинаковой численности; требуется подтверждение заказчика."
		if !slices.Contains(c.result.Dataset.SourceNotes, assumption) {
			c.result.Dataset.SourceNotes = append(c.result.Dataset.SourceNotes, assumption)
		}
	}
	fingerprint, _ := json.Marshal([]any{r.stream, r.event, kind, ids, department, hours, division, fingerprintElement})
	if c.seen[string(fingerprint)] {
		return "duplicate"
	}
	c.seen[string(fingerprint)] = true
	item := seed.PortableCurriculumItem{DepartmentKey: key, Discipline: subject, Kind: kind, Teacher: ids[0], TeacherIDs: ids, RoomType: roomType, SemesterHours: hours}
	for _, e := range groups {
		audience := seed.PortableAudience{Group: e.group, Division: division}
		if division != "" {
			groupElement := element
			if assumedBySize {
				groupElement = strconv.Itoa(e.size)
			}
			groupDivision := [3]string{e.group, division, groupElement}
			part := c.divisions[groupDivision]
			if part == 0 {
				for existing, value := range c.divisions {
					if existing[0] == e.group && existing[1] == division {
						part = max(part, value)
					}
				}
				part++
				c.divisions[groupDivision] = part
			}
			audience.Part = part
			c.addSubgroup(audience, e.size)
		}
		c.addGroup(e)
		item.Audience = append(item.Audience, audience)
	}
	d := &c.result.Dataset
	for _, t := range teachers {
		if !c.teachers[t.Key] {
			c.teachers[t.Key] = true
			d.Teachers = append(d.Teachers, t)
		}
	}
	if !c.disciplines[subject] {
		c.disciplines[subject] = true
		d.Disciplines = append(d.Disciplines, seed.PortableDiscipline{Key: subject, Name: subject})
	}
	d.CurriculumItems = append(d.CurriculumItems, item)
	return ""
}

func (c *converter) addGroup(e entry) {
	d := &c.result.Dataset
	if i, ok := c.groups[e.group]; ok {
		d.Groups[i].Size = max(d.Groups[i].Size, e.size)
		return
	}
	c.groups[e.group] = len(d.Groups)
	d.Groups = append(d.Groups, seed.PortableGroup{Key: e.group, Course: e.course, Size: e.size, StudyForm: e.form, Program: e.program})
}

func (c *converter) addSubgroup(a seed.PortableAudience, size int) {
	d := &c.result.Dataset
	if i, ok := c.subgroups[a]; ok {
		d.Subgroups[i].Size = max(d.Subgroups[i].Size, size)
		return
	}
	c.subgroups[a] = len(d.Subgroups)
	d.Subgroups = append(d.Subgroups, seed.PortableSubgroup{Group: a.Group, Division: a.Division, Part: a.Part, Size: size})
}
