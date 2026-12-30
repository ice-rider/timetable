// Package externalwindows turns explicitly confirmed external-teacher time windows
// into hard weekly availability exceptions.
package externalwindows

import (
	"fmt"
	"strings"
	"time"
)

// Period defines the start and end times of a numbered teaching period.
type Period struct {
	Number int
	Start  string
	End    string
}

// Window specifies a weekly availability interval for one external teacher.
type Window struct {
	Teacher string `json:"teacher"`
	Day     int    `json:"day"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

// Issue identifies a window needing review by its zero-based index, or -1 when availability is missing.
type Issue struct {
	Index int
	Code  string
}

// Block marks a teacher as unavailable for one period on a given weekday.
type Block struct {
	Teacher string
	Day     int
	Period  int
}

// Resolve marks every slot outside a confirmed window unavailable. A pair must
// fit wholly inside a window; a partial intersection is returned for review.
// Days without windows are unavailable for the teacher as well.
func Resolve(teachers []string, windows []Window, periods []Period, days, periodsPerDay int) ([]Block, []Issue, error) {
	if days < 1 || days > 7 || periodsPerDay < 1 || periodsPerDay > 16 {
		return nil, nil, fmt.Errorf("invalid timetable grid")
	}
	known := make(map[string]bool, len(teachers))
	for _, teacher := range teachers {
		if strings.TrimSpace(teacher) == "" || known[teacher] {
			return nil, nil, fmt.Errorf("external teacher keys must be unique and non-empty")
		}
		known[teacher] = true
	}
	periodByNumber := make(map[int][2]int, len(periods))
	for _, period := range periods {
		start, err1 := clock(period.Start)
		end, err2 := clock(period.End)
		if err1 != nil || err2 != nil || period.Number < 1 || period.Number > periodsPerDay || start >= end {
			return nil, nil, fmt.Errorf("invalid period definition")
		}
		if _, duplicate := periodByNumber[period.Number]; duplicate {
			return nil, nil, fmt.Errorf("duplicate period definition")
		}
		periodByNumber[period.Number] = [2]int{start, end}
	}
	if len(periodByNumber) != periodsPerDay {
		return nil, nil, fmt.Errorf("period definitions must cover the timetable grid")
	}
	allowed := make(map[string]map[int]map[int]bool, len(teachers))
	issues := make([]Issue, 0)
	for i, window := range windows {
		if !known[window.Teacher] || window.Day < 0 || window.Day >= days {
			issues = append(issues, Issue{Index: i, Code: "teacher_or_day_unmatched"})
			continue
		}
		start, err1 := clock(window.Start)
		end, err2 := clock(window.End)
		if err1 != nil || err2 != nil || start >= end {
			issues = append(issues, Issue{Index: i, Code: "time_unclear"})
			continue
		}
		if allowed[window.Teacher] == nil {
			allowed[window.Teacher] = make(map[int]map[int]bool)
		}
		if allowed[window.Teacher][window.Day] == nil {
			allowed[window.Teacher][window.Day] = make(map[int]bool)
		}
		for number := 1; number <= periodsPerDay; number++ {
			period := periodByNumber[number]
			if period[0] >= start && period[1] <= end {
				allowed[window.Teacher][window.Day][number] = true
			} else if period[0] < end && period[1] > start {
				issues = append(issues, Issue{Index: i, Code: "partial_period_overlap"})
			}
		}
	}
	for _, teacher := range teachers {
		hasPair := false
		for _, periods := range allowed[teacher] {
			if len(periods) > 0 {
				hasPair = true
				break
			}
		}
		if !hasPair {
			issues = append(issues, Issue{Index: -1, Code: "windows_missing"})
		}
	}
	if len(issues) != 0 {
		return nil, issues, nil
	}
	blocks := make([]Block, 0, len(teachers)*days*periodsPerDay)
	for _, teacher := range teachers {
		for day := 0; day < days; day++ {
			for period := 1; period <= periodsPerDay; period++ {
				if !allowed[teacher][day][period] {
					blocks = append(blocks, Block{Teacher: teacher, Day: day, Period: period})
				}
			}
		}
	}
	return blocks, nil, nil
}

func clock(value string) (int, error) {
	parsed, err := time.Parse("15:04", strings.TrimSpace(value))
	if err != nil {
		return 0, err
	}
	return parsed.Hour()*60 + parsed.Minute(), nil
}
