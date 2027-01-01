package query

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/model"
)

// change_days.go 变更页按天分段：一天里之后变差了的在前，平常事另放

// dayOf 这一行是看的人那边的哪一天
func dayOf(row model.ChangeRow, zone *time.Location) string {
	at, err := time.Parse(time.RFC3339, row.At)
	if err != nil {
		return ""
	}
	return at.In(zone).Format(time.DateOnly)
}

// dayEnd 第 want 行那一天到第几行为止；后面的行都还是同一天时是最后一行（没取完时调用方会再多取）
func dayEnd(rows []model.ChangeRow, want int, zone *time.Location) int {
	if want > len(rows) {
		return want
	}
	day := dayOf(rows[want-1], zone)
	for i := want; i < len(rows); i++ {
		if dayOf(rows[i], zone) != day {
			return i
		}
	}
	return len(rows)
}

// changeDays 按天分段（rows 最新的在前）；split 为假时平常事也照列
func changeDays(rows []model.ChangeRow, zone *time.Location, split bool) []model.ChangeDay {
	days := []model.ChangeDay{}
	for _, row := range rows {
		date := dayOf(row, zone)
		if len(days) == 0 || days[len(days)-1].Date != date {
			days = append(days, model.ChangeDay{Date: date, Rows: []model.ChangeRow{}, Routine: []model.ChangeRow{}, Kinds: []model.ChangeCount{}})
		}
		day := &days[len(days)-1]
		if split && changes.Routine(row.Items[0]) {
			day.Routine = append(day.Routine, row)
			day.Kinds = countKind(day.Kinds, row.Items[0].Kind)
			continue
		}
		day.Rows = append(day.Rows, row)
	}
	for i := range days {
		slices.SortStableFunc(days[i].Rows, func(a, b model.ChangeRow) int { return worseFirst(a) - worseFirst(b) })
		slices.SortStableFunc(days[i].Kinds, func(a, b model.ChangeCount) int { return b.Count - a.Count })
	}
	return days
}

func worseFirst(r model.ChangeRow) int {
	if r.After != nil && r.After.Tone == model.ToneWarn {
		return 0
	}
	return 1
}

func countKind(list []model.ChangeCount, kind string) []model.ChangeCount {
	if i := slices.IndexFunc(list, func(c model.ChangeCount) bool { return c.Kind == kind }); i >= 0 {
		list[i].Count++
		return list
	}
	return append(list, model.ChangeCount{Kind: kind, Count: 1})
}
