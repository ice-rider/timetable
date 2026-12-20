package api

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
)

type roomDepartmentView struct {
	ID                  int64    `json:"id"`
	Building            string   `json:"building"`
	Name                string   `json:"name"`
	Floor               string   `json:"floor"`
	Status              string   `json:"status"`
	Equipment           []string `json:"equipment"`
	Source              string   `json:"source"`
	SourcePrefix        string   `json:"source_prefix"`
	SuggestedDepartment string   `json:"suggested_department"`
	SuggestionStatus    string   `json:"suggestion_status"`
	Confirmed           bool     `json:"confirmed"`
	DepartmentKeys      []string `json:"department_keys"`
	Shared              bool     `json:"shared"`
	SourceChanged       bool     `json:"source_changed"`
}

var roomDepartmentPrefix = regexp.MustCompile(`^([0-9]+)\s*[-–—]\s*(.*)$`)
var roomDepartmentCode = regexp.MustCompile(`^[0-9]+$`)

func roomSourceName(source string) (prefix, name string) {
	source = strings.TrimSpace(source)
	if match := roomDepartmentPrefix.FindStringSubmatch(source); match != nil {
		return match[1], domain.NormalizeDepartmentAlias(match[2])
	}
	if roomDepartmentCode.MatchString(source) {
		return source, ""
	}
	return "", domain.NormalizeDepartmentAlias(source)
}

func (s *server) listRoomDepartments(w http.ResponseWriter, r *http.Request) {
	s.read(w, r, func(ctx context.Context, q *db.Queries) (any, error) {
		rooms, err := q.ListRoomDepartments(ctx)
		if err != nil {
			return nil, err
		}
		departments, err := q.ListDepartments(ctx)
		if err != nil {
			return nil, err
		}
		byName := make(map[string][]string)
		for _, d := range departments {
			name := domain.NormalizeDepartmentAlias(d.Name)
			byName[name] = append(byName[name], d.Key)
		}
		out := make([]roomDepartmentView, 0, len(rooms))
		for _, room := range rooms {
			prefix, name := roomSourceName(room.SourceDepartment)
			hint, status := "", "unresolved"
			switch candidates := byName[name]; len(candidates) {
			case 1:
				hint, status = candidates[0], "resolved"
			case 0:
			default:
				status = "ambiguous"
			}
			out = append(out, roomDepartmentView{ID: room.ID, Building: room.BuildingName, Name: room.Name, Floor: room.SourceFloor,
				Status: room.SourceStatus, Equipment: room.Equipment, Source: room.SourceDepartment, SourcePrefix: prefix,
				SuggestedDepartment: hint, SuggestionStatus: status, Confirmed: room.Confirmed, DepartmentKeys: room.DepartmentKeys,
				Shared: room.Shared, SourceChanged: room.Confirmed && room.ConfirmedSource != room.SourceDepartment})
		}
		return out, nil
	})
}

type roomDepartmentUpdate struct {
	RoomIDs        []int64  `json:"room_ids"`
	DepartmentKeys []string `json:"department_keys"`
	Shared         bool     `json:"shared"`
	Clear          bool     `json:"clear"`
}

func (in *roomDepartmentUpdate) validate() error {
	var v validator
	v.between("room_ids", int64(len(in.RoomIDs)), 1, 500)
	v.between("department_keys", int64(len(in.DepartmentKeys)), 0, 100)
	if in.Clear && (in.Shared || len(in.DepartmentKeys) > 0) {
		v.addf("clear", "cannot be combined with an assignment")
	}
	for _, id := range in.RoomIDs {
		v.positive("room_ids", id)
	}
	for _, key := range in.DepartmentKeys {
		v.code("department_keys", key)
	}
	return v.err()
}

func (s *server) updateRoomDepartments(w http.ResponseWriter, r *http.Request) {
	var in roomDepartmentUpdate
	if !s.decode(w, r, &in) {
		return
	}
	slices.Sort(in.RoomIDs)
	in.RoomIDs = slices.Compact(in.RoomIDs)
	slices.Sort(in.DepartmentKeys)
	in.DepartmentKeys = slices.Compact(in.DepartmentKeys)
	s.mutate(w, r, mutation{entity: "room_departments", op: opWrite, status: http.StatusOK,
		run: func(ctx context.Context, q *db.Queries, c *store.Change) (any, error) {
			for _, id := range in.RoomIDs {
				room, err := q.LockRoomDepartmentTarget(ctx, id)
				if err != nil {
					return nil, orNotFound(err, "room")
				}
				if err = applyRoomDepartments(ctx, q, room, in); err != nil {
					return nil, err
				}
			}
			c.After = in
			return in, nil
		}})
}

func applyRoomDepartments(ctx context.Context, q *db.Queries, room db.LockRoomDepartmentTargetRow, in roomDepartmentUpdate) error {
	if in.Clear {
		return q.DeleteRoomDepartmentConfirmation(ctx, db.DeleteRoomDepartmentConfirmationParams{BuildingName: room.BuildingName, RoomName: room.RoomName})
	}
	if err := q.UpsertRoomDepartmentConfirmation(ctx, db.UpsertRoomDepartmentConfirmationParams{
		BuildingName: room.BuildingName, RoomName: room.RoomName, Shared: in.Shared, ConfirmedSource: room.SourceDepartment,
	}); err != nil {
		return err
	}
	if err := q.ClearRoomDepartmentMembers(ctx, db.ClearRoomDepartmentMembersParams{BuildingName: room.BuildingName, RoomName: room.RoomName}); err != nil {
		return err
	}
	for _, key := range in.DepartmentKeys {
		if err := q.AddRoomDepartmentMember(ctx, db.AddRoomDepartmentMemberParams{BuildingName: room.BuildingName, RoomName: room.RoomName, DepartmentKey: key}); err != nil {
			return err
		}
	}
	return nil
}
