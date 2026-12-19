package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/engine"
	"github.com/istu-pro-dev/timetable/backend/internal/httpx"
	"github.com/istu-pro-dev/timetable/backend/internal/store"
	"github.com/istu-pro-dev/timetable/backend/internal/store/db"
	"github.com/jackc/pgx/v5"
)

type datasetCourseTermItem struct {
	ItemID             int64              `json:"item_id"`
	Discipline         string             `json:"discipline"`
	Kind               string             `json:"kind"`
	RequiredHours      int                `json:"required_hours"`
	ReserveOccurrences int                `json:"draft_reserve_occurrences"`
	Editable           bool               `json:"editable"`
	Reason             string             `json:"reason,omitempty"`
	CourseTerm         *engine.CourseTerm `json:"course_term"`
}

type datasetCourseTermView struct {
	DatasetVersionID int64                   `json:"dataset_version_id"`
	Revision         int64                   `json:"revision"`
	SemesterWeeks    int                     `json:"semester_weeks"`
	Items            []datasetCourseTermItem `json:"items"`
}

type patchCourseTermInput struct {
	Revision   *int64          `json:"revision"`
	CourseTerm json.RawMessage `json:"course_term"`
}

func (s *server) registerCourseTerms() {
	const base = "/api/dataset-versions/{dataset_version_id}/course-terms"
	admin := auth.Require(auth.RoleAdmin)
	s.handle("GET "+base, admin(s.withStore(http.HandlerFunc(s.getDatasetCourseTerms))))
	s.handle("PUT "+base+"/{item_id}", admin(s.withStore(http.HandlerFunc(s.putDatasetCourseTerm))))
}

// Keep the editor tied to the same very version the dispatcher has open.
// The shared pointer lock blocks dataset replacement until this request ends.
func activeCourseTermDataset(ctx context.Context, q *db.Queries, tx pgx.Tx, version int64) (int, error) {
	active, err := q.ShareActiveDataset(ctx)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (!active.Valid || active.Int64 != version) {
		return 0, &apiError{http.StatusConflict, "dataset_changed", "Активный набор сменился. Откройте настройки новой версии."}
	}
	if err != nil {
		return 0, err
	}
	var exact bool
	var weeks int
	err = tx.QueryRow(ctx, `SELECT COALESCE((d.payload->>'exact_weeks')::boolean,false),
		COALESCE((d.payload->>'semester_weeks')::integer,0)
		FROM dataset_documents dd JOIN source_document_versions d ON d.id=dd.document_version_id
		WHERE dd.dataset_version_id=$1 AND dd.kind='portable_dataset'`, version).Scan(&exact, &weeks)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !exact {
		return 0, nil
	}
	return weeks, err
}

func loadCourseTermDraft(ctx context.Context, tx pgx.Tx, version int64, lock bool) (int64, map[int64]engine.CourseTerm, error) {
	const query = `SELECT revision,terms FROM dataset_course_term_drafts WHERE dataset_version_id=$1`
	statement := query
	if lock {
		statement += " FOR UPDATE"
	}
	var revision int64
	var raw []byte
	terms := make(map[int64]engine.CourseTerm)
	err := tx.QueryRow(ctx, statement, version).Scan(&revision, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, terms, nil
	}
	if err != nil {
		return 0, nil, err
	}
	if err := json.Unmarshal(raw, &terms); err != nil {
		return 0, nil, err
	}
	return revision, terms, nil
}

func datasetCourseTermsView(ctx context.Context, tx pgx.Tx, version, revision int64, weeks int, terms map[int64]engine.CourseTerm) (datasetCourseTermView, error) {
	out := datasetCourseTermView{DatasetVersionID: version, Revision: revision, SemesterWeeks: weeks, Items: []datasetCourseTermItem{}}
	rows, err := tx.Query(ctx, `SELECT c.id,d.name,c.kind::text,COALESCE(c.semester_hours,0),COUNT(l.id)
		FROM curriculum_items c JOIN disciplines d ON d.id=c.discipline_id
		LEFT JOIN lessons l ON l.curriculum_item_id=c.id AND l.draft_reserve
		GROUP BY c.id,d.name ORDER BY d.name,c.id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	external := os.Getenv("TIMETABLE_SEMESTER_CONFIG") != ""
	for rows.Next() {
		var item datasetCourseTermItem
		if err := rows.Scan(&item.ItemID, &item.Discipline, &item.Kind, &item.RequiredHours, &item.ReserveOccurrences); err != nil {
			return out, err
		}
		switch {
		case external:
			item.Reason = "Используется внешний календарь. Для этого стенда сроки меняются в локальном calendar.json."
		case weeks == 0:
			item.Reason = "Редактор сроков доступен только для набора с точными учебными неделями."
		case !engine.CourseTermEditable(item.Kind, item.Discipline, item.RequiredHours):
			item.Reason = "Срок задаётся специальными правилами или датами исходного источника."
		default:
			item.Editable = true
		}
		if term, found := terms[item.ItemID]; found {
			item.CourseTerm = &term
		}
		out.Items = append(out.Items, item)
	}
	return out, rows.Err()
}

func (s *server) getDatasetCourseTerms(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "dataset_version_id")
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	ctx := r.Context()
	var out datasetCourseTermView
	err = s.store.InTx(ctx, func(q *db.Queries, tx pgx.Tx) error {
		weeks, err := activeCourseTermDataset(ctx, q, tx, id)
		if err != nil {
			return err
		}
		rev, terms, err := loadCourseTermDraft(ctx, tx, id, false)
		if err != nil {
			return err
		}
		out, err = datasetCourseTermsView(ctx, tx, id, rev, weeks, terms)
		return err
	})
	if err != nil {
		s.writeError(w, err, opRead)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *server) putDatasetCourseTerm(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "dataset_version_id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	itemID, err := pathID(r, "item_id")
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	var input patchCourseTermInput
	if err := httpx.DecodeJSON(w, r, &input, 4096); err != nil {
		s.writeError(w, badRequest(err.Error()), opWrite)
		return
	}
	if input.Revision == nil || *input.Revision < 0 || len(input.CourseTerm) == 0 {
		s.writeError(w, unprocessable("Укажите revision и значение course_term либо null."), opWrite)
		return
	}
	var updated *engine.CourseTerm
	if !bytes.Equal(bytes.TrimSpace(input.CourseTerm), []byte("null")) {
		updated = new(engine.CourseTerm)
		decoder := json.NewDecoder(bytes.NewReader(input.CourseTerm))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(updated); err != nil {
			s.writeError(w, unprocessable("Срок курса должен быть объектом с допустимыми полями."), opWrite)
			return
		}
	}
	ctx := r.Context()
	p, _ := auth.FromContext(ctx)
	var out datasetCourseTermView
	_, err = s.store.WithAudit(ctx, p.Actor(), store.Change{
		Entity: "dataset_course_term", EntityID: fmt.Sprintf("%d:%d", id, itemID), Reason: "edit course term for future scenarios",
	}, func(q *db.Queries, tx pgx.Tx, event *store.Change) error {
		weeks, err := activeCourseTermDataset(ctx, q, tx, id)
		if err != nil {
			return err
		}
		if weeks == 0 || os.Getenv("TIMETABLE_SEMESTER_CONFIG") != "" {
			return unprocessable("Редактор сроков недоступен для текущего набора или внешнего календаря.")
		}
		var kind, discipline string
		var hours int
		if err := tx.QueryRow(ctx, `SELECT c.kind::text,d.name,COALESCE(c.semester_hours,0) FROM curriculum_items c
			JOIN disciplines d ON d.id=c.discipline_id WHERE c.id=$1`, itemID).Scan(&kind, &discipline, &hours); err != nil {
			return orNotFound(err, "curriculum item")
		}
		if updated != nil {
			if !engine.CourseTermEditable(kind, discipline, hours) {
				return unprocessable("Срок этой позиции задаётся специальными правилами.")
			}
			if updated.StartWeek < 0 || updated.StartWeek > weeks || updated.TeachingWeeks < 1 ||
				updated.TeachingWeeks > weeks || updated.StartWeek > 0 && updated.StartWeek+updated.TeachingWeeks-1 > weeks {
				return unprocessable("Начало и длительность курса должны укладываться в учебные недели набора.")
			}
			if updated.DraftSurplusHours < 0 || updated.DraftSurplusHours > 104 || updated.DraftSurplusHours%2 != 0 ||
				kind == "lab" && updated.DraftSurplusHours != 0 {
				return unprocessable("Черновой избыток допустим для обычных занятий: от 0 до 104 академических часов, кратно двум.")
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO dataset_course_term_drafts(dataset_version_id) VALUES($1)
			ON CONFLICT (dataset_version_id) DO NOTHING`, id); err != nil {
			return err
		}
		rev, terms, err := loadCourseTermDraft(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if rev != *input.Revision {
			return &apiError{http.StatusConflict, "course_terms_stale", "Сроки изменились в другой вкладке. Загрузите текущую версию перед сохранением."}
		}
		previous := terms[itemID]
		_, originallyConfigured := terms[itemID]
		event.Before = map[string]any{"revision": rev, "configured": originallyConfigured, "course_term": previous}
		if updated == nil {
			delete(terms, itemID)
		} else {
			terms[itemID] = *updated
		}
		raw, err := json.Marshal(terms)
		if err != nil {
			return err
		}
		rev++
		if _, err := tx.Exec(ctx, `UPDATE dataset_course_term_drafts SET revision=$2,terms=$3 WHERE dataset_version_id=$1`, id, rev, raw); err != nil {
			return err
		}
		event.After = map[string]any{"revision": rev, "course_term": updated}
		out, err = datasetCourseTermsView(ctx, tx, id, rev, weeks, terms)
		return err
	})
	if err != nil {
		s.writeError(w, err, opWrite)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, out)
}
