package aiops

import (
	"slices"
	"time"
)

// PlannedRepeat 计划内的中断收成一行：同一个来源（同一个工作负载的发布、同一条维护时段、同一台节点）这些天里断过几次
type PlannedRepeat struct {
	// Expected 哪一种、叫什么（最近一次的）
	Expected IncidentExpected `json:"expected"`
	// IncidentID 最近一次里的一起
	IncidentID string `json:"incidentId"`
	// Times 断过几次（一次带出好几个对象的算一次）；Objects 最近一次断了几个对象，Ongoing 其中还断着的
	Times   int       `json:"times"`
	Objects int       `json:"objects"`
	Ongoing int       `json:"ongoing"`
	LastAt  time.Time `json:"lastAt"`
	// TypicalSeconds 每次断多久（各起的中位数）；一起都没断完为 null
	TypicalSeconds *int64 `json:"typicalSeconds"`
}

// PlannedRepeatsOf 计划内的各起（新的在前）收成几行，最近断过的在前
func PlannedRepeatsOf(planned []*Incident) []PlannedRepeat {
	type source struct{ kind, label string }
	out := []PlannedRepeat{}
	at := map[source]int{}
	heads := map[source]*Incident{}
	lasted := map[source][]int64{}
	sorted := slices.Clone(planned)
	slices.SortStableFunc(sorted, func(a, b *Incident) int { return b.StartedAt.Compare(a.StartedAt) })
	for _, inc := range sorted {
		if !inc.IsExpected() {
			continue
		}
		key := source{inc.Expected.Kind, inc.Expected.Label}
		i, known := at[key]
		if !known {
			i = len(out)
			at[key] = i
			out = append(out, PlannedRepeat{Expected: *inc.Expected, IncidentID: inc.ID, LastAt: inc.StartedAt})
		}
		row := &out[i]
		if heads[key] == nil || !sameInterruption(heads[key], inc) {
			heads[key] = inc
			row.Times++
		}
		if row.Times == 1 {
			row.Objects++
			if inc.State == StateWarning || inc.State == StateIncident {
				row.Ongoing++
			}
		}
		if r := inc.Recovery(); r.Recovered && inc.ActiveSeconds > 0 {
			lasted[key] = append(lasted[key], inc.ActiveSeconds)
		}
	}
	for key, seconds := range lasted {
		slices.Sort(seconds)
		out[at[key]].TypicalSeconds = &seconds[len(seconds)/2]
	}
	return out
}

// sameInterruption 是不是同一次：同一种来源、同一个编号，且两起各自从开始到截止的那段有重叠；同一条每周的时段，上一周与这一周不重叠
func sameInterruption(head, inc *Incident) bool {
	a, b := head.Expected, inc.Expected
	return b.Kind == a.Kind && b.Ref == a.Ref && inc.StartedAt.Before(a.Until) && head.StartedAt.Before(b.Until)
}

// WithoutNotifySettings 去掉维护时段的名字与编号的副本
func (r PlannedRepeat) WithoutNotifySettings() PlannedRepeat {
	r.Expected = r.Expected.withoutWindowName()
	return r
}
