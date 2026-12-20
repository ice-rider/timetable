package db

import "context"

// ExternalPE reflects a verified external OFP source row in the active projection.
type ExternalPE struct {
	SourceID, Sheet           string
	Row                       int
	GroupID                   int64
	Division                  string
	Part, Day, DeclaredPeriod int16
	StartMinute, EndMinute    int16
	Weeks                     int64
	TeacherIDs                []int64
}

// AddExternalPE persists one block within the surrounding dataset projection transaction.
func (q *Queries) AddExternalPE(ctx context.Context, row ExternalPE) error {
	_, err := q.db.Exec(ctx, `INSERT INTO external_pe
	    (source_id,source_sheet,source_row,group_id,division,part,day,declared_period,start_minute,end_minute,weeks,teacher_ids)
	    VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		row.SourceID, row.Sheet, row.Row, row.GroupID, row.Division, row.Part, row.Day, row.DeclaredPeriod,
		row.StartMinute, row.EndMinute, row.Weeks, row.TeacherIDs)
	return err
}

// ListExternalPE returns the active projection in stable source order.
func (q *Queries) ListExternalPE(ctx context.Context) ([]ExternalPE, error) {
	rows, err := q.db.Query(ctx, `SELECT source_id,source_sheet,source_row,group_id,division,part,day,declared_period,start_minute,end_minute,weeks,teacher_ids
	  FROM external_pe ORDER BY source_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExternalPE
	for rows.Next() {
		var row ExternalPE
		if err := rows.Scan(&row.SourceID, &row.Sheet, &row.Row, &row.GroupID, &row.Division, &row.Part, &row.Day, &row.DeclaredPeriod, &row.StartMinute, &row.EndMinute, &row.Weeks, &row.TeacherIDs); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
