package seed

import (
	"fmt"
	"strings"
)

// PortableExternalPE is one exact-clock source event. Empty weeks mean the
// workbook specifies a weekday without confirming semester weeks.
type PortableExternalPE struct {
	SourceID       string   `json:"source_id"`
	Sheet          string   `json:"sheet"`
	SourceRow      int      `json:"source_row"`
	Group          string   `json:"group"`
	Division       string   `json:"division,omitempty"`
	Part           uint8    `json:"part,omitempty"`
	Day            int      `json:"day"`
	DeclaredPeriod int      `json:"declared_period"`
	StartMinute    int      `json:"start_minute"`
	EndMinute      int      `json:"end_minute"`
	Weeks          []int    `json:"weeks,omitempty"`
	Teachers       []string `json:"teachers,omitempty"`
}

// ExternalPE is an OFP source row with checked dataset-local references.
type ExternalPE struct {
	SourceID, Sheet                             string
	Row                                         int
	Group                                       int
	Division                                    string
	Part                                        uint8
	Day, DeclaredPeriod, StartMinute, EndMinute int
	Weeks                                       uint64
	Teachers                                    []int
}

func (p PortableDataset) decodeExternalPE(d *Dataset, groups map[string]int, subs map[string]bool, teachers map[string]int) error {
	seen := make(map[string]bool, len(p.ExternalPE))
	for i, v := range p.ExternalPE {
		bad := func(reason string) error { return fmt.Errorf("external_pe[%d]: %s", i, reason) }
		if strings.TrimSpace(v.SourceID) == "" || strings.TrimSpace(v.Sheet) == "" || v.SourceRow < 1 || seen[v.SourceID] {
			return bad("source reference is missing or duplicated")
		}
		seen[v.SourceID] = true
		g, ok := groups[v.Group]
		if !ok || (v.Division == "") != (v.Part == 0) || v.Part != 0 && !subs[fmt.Sprintf("%d/%s/%d", g, v.Division, v.Part)] {
			return bad("attendance must reference an exact group or subgroup")
		}
		if v.Day < 0 || v.Day >= d.Days || v.DeclaredPeriod < 1 || v.DeclaredPeriod > 16 ||
			v.StartMinute < 0 || v.StartMinute >= v.EndMinute || v.EndMinute > 1439 {
			return bad("invalid source day, period label or clock interval")
		}
		item := ExternalPE{SourceID: v.SourceID, Sheet: v.Sheet, Row: v.SourceRow, Group: g, Division: v.Division, Part: v.Part,
			Day: v.Day, DeclaredPeriod: v.DeclaredPeriod, StartMinute: v.StartMinute, EndMinute: v.EndMinute}
		for _, wk := range v.Weeks {
			if wk < 1 || wk > d.SemesterWeeks || wk > 52 || item.Weeks&(uint64(1)<<uint(wk-1)) != 0 {
				return bad("invalid or duplicate teaching week")
			}
			item.Weeks |= uint64(1) << uint(wk-1)
		}
		assigned := make(map[int]bool, len(v.Teachers))
		for _, key := range v.Teachers {
			id, ok := teachers[key]
			if !ok || assigned[id] {
				return bad("teacher reference is unknown or repeated")
			}
			assigned[id] = true
			item.Teachers = append(item.Teachers, id)
		}
		d.ExternalPE = append(d.ExternalPE, item)
	}
	return nil
}

func (p *PortableDataset) encodeExternalPE(d *Dataset) {
	for _, v := range d.ExternalPE {
		item := PortableExternalPE{SourceID: v.SourceID, Sheet: v.Sheet, SourceRow: v.Row, Group: d.Groups[v.Group].Name,
			Division: v.Division, Part: v.Part, Day: v.Day, DeclaredPeriod: v.DeclaredPeriod, StartMinute: v.StartMinute, EndMinute: v.EndMinute}
		for wk := 1; wk <= 52; wk++ {
			if v.Weeks&(uint64(1)<<uint(wk-1)) != 0 {
				item.Weeks = append(item.Weeks, wk)
			}
		}
		for _, id := range v.Teachers {
			item.Teachers = append(item.Teachers, fmt.Sprintf("teacher-%d", id+1))
		}
		p.ExternalPE = append(p.ExternalPE, item)
	}
}
