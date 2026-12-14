package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/employment"
	roomingest "github.com/istu-pro-dev/timetable/backend/internal/ingest/rooms"
	"github.com/istu-pro-dev/timetable/backend/internal/ingest/sheet"
	"github.com/istu-pro-dev/timetable/backend/internal/seed"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5/pgtype"
)

type roomWorkbookPreviewInput struct {
	Workbook      []byte               `json:"workbook"`
	Base          seed.PortableDataset `json:"base"`
	BuildingKeys  map[string]string    `json:"building_keys"`
	RoomTypeCodes map[string]string    `json:"room_type_codes"`
}

type employmentWorkbookPreviewInput struct {
	Workbook []byte               `json:"workbook"`
	Base     seed.PortableDataset `json:"base"`
}

type sourceImportFinding struct {
	Sheet   string `json:"sheet,omitempty"`
	Row     int    `json:"row"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
}

type replacementImpact struct {
	ActiveDatasetVersionID *int64 `json:"active_dataset_version_id,omitempty"`
	SchedulesToArchive     int64  `json:"schedules_to_archive"`
	Description            string `json:"description"`
}

func (s *server) registerSourceImports() {
	admin := func(pattern string, h http.HandlerFunc) {
		s.handle(pattern, auth.Require(auth.RoleAdmin)(s.withStore(h)))
	}
	admin("POST /api/dataset/rooms/preview", s.previewRoomWorkbook)
	admin("POST /api/dataset/employment/preview", s.previewEmploymentWorkbook)
	admin("GET /api/dataset/replacement-impact", s.getReplacementImpact)
}

func (s *server) getReplacementImpact(w http.ResponseWriter, r *http.Request) {
	impact, err := s.currentReplacementImpact(r)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, impact)
}

func (s *server) previewRoomWorkbook(w http.ResponseWriter, r *http.Request) {
	var in roomWorkbookPreviewInput
	if err := httpx.DecodeJSON(w, r, &in, maxDatasetBody); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "Invalid room workbook preview request.")
		return
	}
	if _, err := in.Base.ToDataset(); err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", err.Error())
		return
	}
	book, err := sheet.Read(in.Workbook)
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "Could not read the room workbook.")
		return
	}
	parsed := roomingest.Parse(book)
	findings := make([]sourceImportFinding, 0, len(parsed.Issues)+len(parsed.Rooms))
	for _, issue := range parsed.Issues {
		findings = append(findings, sourceImportFinding{Sheet: issue.Sheet, Row: issue.Row, Code: issue.Code, Message: issue.Message, Status: "warning"})
	}
	buildingLabels := uniqueRoomValues(parsed.Rooms, func(row roomingest.Room) string { return row.Building })
	typeLabels := uniqueRoomValues(parsed.Rooms, func(row roomingest.Room) string { return row.Type })
	validBuildings := make(map[string]bool, len(in.Base.Buildings))
	for _, building := range in.Base.Buildings {
		validBuildings[building.Key] = true
	}
	validTypes := make(map[string]bool, len(in.Base.RoomTypes))
	for _, roomType := range in.Base.RoomTypes {
		validTypes[roomType.Code] = true
	}
	baseRoomCounts := make(map[string]int, len(in.Base.Rooms))
	baseRoomNumberCounts := make(map[string]int, len(in.Base.Rooms))
	for _, room := range in.Base.Rooms {
		baseRoomCounts[portableBuildingRoom(room.Building, room.Name)]++
		baseRoomNumberCounts[strings.TrimSpace(room.Name)]++
	}
	eligible := 0
	for _, row := range parsed.Rooms {
		if !row.Eligible {
			building := strings.TrimSpace(in.BuildingKeys[row.Building])
			number := strings.TrimSpace(row.Number)
			collision := validBuildings[building] && number != "" && baseRoomCounts[portableBuildingRoom(building, number)] > 0
			if collision {
				findings = append(findings, sourceImportFinding{
					Sheet: row.Sheet, Row: row.Row, Code: "source_room_not_assignable_existing",
					Message: "Источник помечает существующую аудиторию как непригодную; замена заблокирована, чтобы она не осталась доступной для планирования.",
					Status:  "unresolved",
				})
			} else if number != "" && !validBuildings[building] && baseRoomNumberCounts[number] > 0 {
				code := "building_mapping_required_for_existing_room"
				message := "Сопоставьте корпус этой непригодной строки: номер встречается в существующем наборе, и нужно исключить сохранение устаревшей доступной аудитории."
				if strings.TrimSpace(row.Building) == "" {
					code = "source_building_missing_for_existing_room"
					message = "В строке источника не указан корпус, а этот номер есть в наборе; исправьте строку, чтобы исключить сохранение устаревшей доступной аудитории."
				}
				findings = append(findings, sourceImportFinding{
					Sheet: row.Sheet, Row: row.Row, Code: code, Message: message,
					Status: "unresolved",
				})
			}
			continue
		}
		eligible++
		if key := strings.TrimSpace(in.BuildingKeys[row.Building]); key == "" || !validBuildings[key] {
			findings = append(findings, sourceImportFinding{Sheet: row.Sheet, Row: row.Row, Code: "building_mapping_required", Message: "Укажите соответствие корпуса справочнику набора.", Status: "unresolved"})
		}
		if code := strings.TrimSpace(in.RoomTypeCodes[row.Type]); code == "" || !validTypes[code] {
			findings = append(findings, sourceImportFinding{Sheet: row.Sheet, Row: row.Row, Code: "room_type_mapping_required", Message: "Укажите соответствие типа аудитории справочнику набора.", Status: "unresolved"})
		}
	}
	impact, err := s.currentReplacementImpact(r)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	canReplace := eligible > 0 && !hasUnresolvedImportFindings(findings)
	if !canReplace {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"dataset": nil, "findings": findings, "source_buildings": buildingLabels, "source_room_types": typeLabels,
			"can_replace": false, "replacement_impact": impact,
		})
		return
	}
	portable, err := seed.PortableRooms(parsed, in.BuildingKeys, in.RoomTypeCodes)
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", err.Error())
		return
	}
	portableKeys := make(map[string]int, len(portable))
	for _, room := range portable {
		portableKeys[room.Key]++
	}
	for _, source := range parsed.Rooms {
		if !source.Eligible {
			continue
		}
		key := mappedRoomKey(in.BuildingKeys[source.Building], source.Number)
		if portableKeys[key] > 1 {
			findings = append(findings, sourceImportFinding{Sheet: source.Sheet, Row: source.Row, Code: "duplicate_mapped_room", Message: "Несколько строк после сопоставления дают один ключ аудитории; требуется сверка.", Status: "unresolved"})
		}
	}
	if hasUnresolvedImportFindings(findings) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"dataset": nil, "findings": findings, "source_buildings": buildingLabels, "source_room_types": typeLabels,
			"can_replace": false, "replacement_impact": impact,
		})
		return
	}
	base := in.Base
	byBuildingRoom := make(map[string][]int, len(base.Rooms))
	roomKeys := make(map[string]bool, len(base.Rooms))
	for i, room := range base.Rooms {
		key := portableBuildingRoom(room.Building, room.Name)
		byBuildingRoom[key] = append(byBuildingRoom[key], i)
		roomKeys[room.Key] = true
	}
	updated := 0
	sourceRowsByKey := make(map[string][]roomingest.Room)
	for _, source := range parsed.Rooms {
		if source.Eligible {
			key := portableBuildingRoom(in.BuildingKeys[source.Building], source.Number)
			sourceRowsByKey[key] = append(sourceRowsByKey[key], source)
		}
	}
	for _, room := range portable {
		key := portableBuildingRoom(room.Building, room.Name)
		matches := byBuildingRoom[key]
		if len(matches) > 1 {
			for _, source := range sourceRowsByKey[key] {
				findings = append(findings, sourceImportFinding{Sheet: source.Sheet, Row: source.Row, Code: "ambiguous_existing_room", Message: "В наборе есть несколько аудиторий с тем же корпусом и номером.", Status: "unresolved"})
			}
			continue
		}
		if len(matches) == 1 {
			i := matches[0]
			room.Key = base.Rooms[i].Key
			base.Rooms[i] = room
			updated++
			continue
		}
		if roomKeys[room.Key] {
			for _, source := range sourceRowsByKey[key] {
				findings = append(findings, sourceImportFinding{Sheet: source.Sheet, Row: source.Row, Code: "room_key_collision", Message: "Ключ новой аудитории совпадает с другой записью набора.", Status: "unresolved"})
			}
			continue
		}
		byBuildingRoom[key] = []int{len(base.Rooms)}
		roomKeys[room.Key] = true
		base.Rooms = append(base.Rooms, room)
	}
	if hasUnresolvedImportFindings(findings) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"dataset": nil, "findings": findings, "source_buildings": buildingLabels, "source_room_types": typeLabels,
			"can_replace": false, "replacement_impact": impact,
		})
		return
	}
	const mergeNote = "Аудитории объединены с исходным набором по корпусу и номеру; отсутствующие в этой книге строки сохранены из-за отсутствия устойчивой привязки источника."
	if !slices.Contains(base.SourceNotes, mergeNote) {
		base.SourceNotes = append(base.SourceNotes, mergeNote)
	}
	if _, err := base.ToDataset(); err != nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"dataset":          nil,
			"findings":         append(findings, sourceImportFinding{Code: "merged_dataset_invalid", Message: "Объединённый набор не прошёл проверку ссылок: " + err.Error(), Status: "unresolved"}),
			"source_buildings": buildingLabels, "source_room_types": typeLabels, "can_replace": false, "replacement_impact": impact,
		})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"dataset": base, "findings": findings, "source_buildings": buildingLabels, "source_room_types": typeLabels,
		"can_replace": true, "rooms_added": len(portable) - updated, "rooms_updated": updated, "replacement_impact": impact,
	})
}

func (s *server) previewEmploymentWorkbook(w http.ResponseWriter, r *http.Request) {
	var in employmentWorkbookPreviewInput
	if err := httpx.DecodeJSON(w, r, &in, maxDatasetBody); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "Invalid employment workbook preview request.")
		return
	}
	dataset, err := in.Base.ToDataset()
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", err.Error())
		return
	}
	book, err := sheet.Read(in.Workbook)
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", "Could not read the employment workbook.")
		return
	}
	records, err := employment.Parse(book)
	if err != nil {
		httpx.WriteError(w, http.StatusUnprocessableEntity, "validation_failed", err.Error())
		return
	}
	teachers := make(map[string][]int)
	for i, teacher := range in.Base.Teachers {
		for _, name := range []string{teacher.FullName, teacher.ShortName, teacher.Key} {
			key := domain.NormalizeDepartmentAlias(name)
			if key != "" && !slices.Contains(teachers[key], i) {
				teachers[key] = append(teachers[key], i)
			}
		}
	}
	findings := make([]sourceImportFinding, 0, len(records))
	generated := make([]seed.PortableTeacherAvailability, 0)
	hasManual := make(map[string]bool)
	for _, availability := range in.Base.TeacherAvail {
		hasManual[availability.Teacher] = true
	}
	for _, record := range records {
		finding := sourceImportFinding{Sheet: record.Sheet, Row: record.Row, Status: "ready"}
		ids := teachers[domain.NormalizeDepartmentAlias(record.Teacher)]
		switch len(ids) {
		case 0:
			finding.Code, finding.Message, finding.Status = "teacher_unmatched", "Преподаватель не найден в базовом наборе.", "unresolved"
		case 1:
			teacher := in.Base.Teachers[ids[0]]
			switch record.Status {
			case "dismissed", "parental_leave":
				finding.Code, finding.Message, finding.Status = "employment_status_review", "Статус требует ручной сверки и не меняет доступность автоматически.", "unresolved"
			default:
				category := employment.ClassifyRole(record.PrimaryRole)
				if category == employment.CategoryUnknown {
					finding.Code, finding.Message, finding.Status = "employment_role_review", "Основная должность не содержит подтверждённой метки АУП/УВП.", "unresolved"
				} else if hasManual[teacher.Key] {
					finding.Code, finding.Message, finding.Status = "manual_availability_precedence", "Существующие ручные ограничения сохранены; автоматические окна не добавлены.", "warning"
				} else {
					rules := employment.AvailabilityRules(record, domain.TeacherID(ids[0]+1), uint8(dataset.Days), uint8(dataset.PeriodsPerDay))
					for _, rule := range rules {
						day, parseErr := domain.ParseDay(rule.Days[0])
						if parseErr != nil {
							continue
						}
						for _, period := range rule.Periods {
							entry := seed.PortableTeacherAvailability{Teacher: teacher.Key, Day: int(day), Period: int(period), Parity: db.ParityEvery, Status: db.AvailabilityUnavailable}
							if !slices.ContainsFunc(in.Base.TeacherAvail, func(existing seed.PortableTeacherAvailability) bool {
								return sameTeacherSlot(existing, entry)
							}) && !slices.ContainsFunc(generated, func(existing seed.PortableTeacherAvailability) bool {
								return sameTeacherSlot(existing, entry)
							}) {
								generated = append(generated, entry)
							}
						}
					}
					finding.Message = "Окна доступности рассчитаны по подтверждённой основной должности АУП/УВП; ставка не влияет на расписание."
				}
			}
		default:
			finding.Code, finding.Message, finding.Status = "teacher_ambiguous", "Несколько преподавателей совпадают по имени; требуется ручная сверка.", "unresolved"
		}
		findings = append(findings, finding)
	}
	impact, err := s.currentReplacementImpact(r)
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	canReplace := !hasUnresolvedImportFindings(findings)
	if canReplace {
		in.Base.TeacherAvail = append(in.Base.TeacherAvail, generated...)
	}
	var output any
	if canReplace {
		output = in.Base
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"dataset": output, "findings": findings, "can_replace": canReplace, "replacement_impact": impact,
	})
}

func (s *server) currentReplacementImpact(r *http.Request) (replacementImpact, error) {
	var impact replacementImpact
	var active pgtype.Int8
	err := s.store.Pool().QueryRow(r.Context(), `SELECT ad.dataset_version_id, (SELECT count(*) FROM schedules WHERE NOT archived AND NOT hidden_draft) FROM active_dataset ad WHERE ad.singleton`).Scan(&active, &impact.SchedulesToArchive)
	if err != nil {
		return impact, err
	}
	if active.Valid {
		version := active.Int64
		impact.ActiveDatasetVersionID = &version
	}
	impact.Description = "При активации текущие неархивные расписания будут архивированы; число означает сохранённые расписания, а не этапы пересчёта."
	return impact, nil
}

func uniqueRoomValues(rows []roomingest.Room, value func(roomingest.Room) string) []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, row := range rows {
		v := strings.TrimSpace(value(row))
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}

func hasUnresolvedImportFindings(findings []sourceImportFinding) bool {
	for _, finding := range findings {
		if finding.Status == "unresolved" {
			return true
		}
	}
	return false
}

func mappedRoomKey(building, number string) string {
	return fmt.Sprintf("%d:%s:%s", len(strings.TrimSpace(building)), strings.TrimSpace(building), strings.TrimSpace(number))
}

func portableBuildingRoom(building, name string) string {
	return strings.TrimSpace(building) + "\x00" + strings.TrimSpace(name)
}

func sameTeacherSlot(a, b seed.PortableTeacherAvailability) bool {
	return a.Teacher == b.Teacher && a.Day == b.Day && a.Period == b.Period && a.Parity == b.Parity
}
