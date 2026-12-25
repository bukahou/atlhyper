package chain

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// 「怎么传开的」：一处一行，每一处从它自己开始坏的时刻到好了的时刻。发现的时刻（信号第一次记下）总晚一点，
// 窗口统计要过一阵才降下来，都不能当成坏着的那一段：有曲线的按曲线定，没有的按事件记下的起止

// maxSpreadRows 最多几行，其余只写个数
const maxSpreadRows = 8

// 曲线高过「平时 + 这么多份额 ×（最高 − 平时）」的那几格算坏着；最高比平时高不到 minRise 倍（比例类不到 minRisePoints 个百分点）的看不出坏
const (
	badShare      = 0.25
	minRise       = 1.3
	minRisePoints = 0.5
	// earlyCells 曲线上坏的开始可以比记下的开始早几格；stillCells 最后一格坏的离现在不超过几格算还在坏
	earlyCells = 3
	stillCells = 2
)

// replicaKinds 坏的是副本：画「还能用几个」的一段，不拿内存、耗时这些不相干的曲线顶上
var replicaKinds = map[string]bool{aiops.WhatContainer: true, aiops.WhatRestarted: true, aiops.WhatEvent: true, aiops.WhatUnavailable: true, aiops.WhatNoPods: true, aiops.WhatRollout: true}

// SpreadFacts 组装「怎么传开的」另要的几样
type SpreadFacts struct {
	// Notified 第一条通知送出的时刻；没有为零值
	Notified time.Time
	Signals  []aiops.MemberSignal
	Now      time.Time
}

// WithSpread 各环的曲线、证据、变更都齐了之后，归成「怎么传开的」
func WithSpread(c *model.IncidentChain, detail *aiops.IncidentDetail, facts SpreadFacts) {
	s := model.ChainSpread{Rows: []model.SpreadRow{}, Checked: []model.SpreadName{}, Unchecked: []model.SpreadName{}, Marks: spreadMarks(c, detail, facts.Notified)}
	times, step, _ := axisOf(c)
	start, end := detail.StartedAt, abnormalEndOf(detail, facts.Now)
	live := detail.Clearing == nil && (detail.State == aiops.StateWarning || detail.State == aiops.StateIncident)
	own := subjectRow(c, detail)
	if own != nil {
		own.set(start, end, live)
		s.Rows = append(s.Rows, *own.row)
	}
	for i := range c.Lanes {
		l := &c.Lanes[i]
		switch {
		case l.Type == model.ChainLaneTypeMore:
			s.More += l.Linked.More
			continue
		case own != nil && l.Linked == nil && (l.Type == "pod" || l.Role == model.ChainRoleRoot || l.Role == model.ChainRoleLocalRoot):
			continue // 主体的副本已经合在第一行里
		case l.Health == model.ChainHealthQuiet && isDatabase(l):
			l.Health = model.ChainHealthUnchecked // 数据库只画了曲线，没有单独判过，不说它没问题
		}
		name := model.SpreadName{Lane: l.Key, Name: laneName(l)}
		switch l.Health {
		case model.ChainHealthQuiet:
			s.Checked = append(s.Checked, name)
			continue
		case model.ChainHealthUnchecked:
			s.Unchecked = append(s.Unchecked, name)
			continue
		case model.ChainHealthUnknown:
			continue
		}
		s.Rows = append(s.Rows, laneRow(l, detail, facts.Signals, times, step, start, end, live))
	}
	if len(s.Rows) == 0 && detail.What != nil { // 画不成曲线的（Job、集群日志等）：至少画出从几点坏到几点
		row := model.SpreadRow{Name: detail.SubjectName, Type: detail.SubjectType, Role: model.SpreadSource, Shape: model.SpreadBand, Values: []*float64{}}
		(rowSpan{&row}).set(start, end, live)
		s.Rows = append(s.Rows, row)
	}
	orderSpread(&s)
	c.Spread = s
}

// rowSpan 一行的起止
type rowSpan struct{ row *model.SpreadRow }

func (r rowSpan) set(from, to time.Time, live bool) {
	r.row.From = utc(from)
	if live {
		return
	}
	end := utc(to)
	r.row.To = &end
}

// subjectRow 坏的是工作负载的副本：几个副本合成一行，写断了几个；坏的不是副本、不知道有几个的为 nil
func subjectRow(c *model.IncidentChain, detail *aiops.IncidentDetail) *rowSpan {
	w := detail.What
	if w == nil || w.Replicas == nil || !replicaKinds[w.Kind] {
		return nil
	}
	row := &model.SpreadRow{Name: detail.SubjectName, Type: detail.SubjectType, Role: model.SpreadSource, Shape: model.SpreadBand, Values: []*float64{},
		Replicas: &model.SpreadReplicas{Desired: w.Replicas.Desired, Down: w.Replicas.Down}}
	for i := range c.Lanes {
		if l := &c.Lanes[i]; l.Linked == nil && (l.Role == model.ChainRoleRoot || l.Role == model.ChainRoleLocalRoot) {
			row.Lane = l.Key
			break
		}
	}
	return &rowSpan{row}
}

func laneRow(l *model.ChainLane, detail *aiops.IncidentDetail, signals []aiops.MemberSignal, times []time.Time, step time.Duration, start, end time.Time, live bool) model.SpreadRow {
	row := model.SpreadRow{Lane: l.Key, Name: laneName(l), Type: l.Type, Role: spreadRole(l), Shape: model.SpreadBand, Metric: l.Metric, Values: []*float64{}, Failures: l.ProbeFailures}
	from, to, going := laneSpan(l, detail, signals, start, end, live)
	if linked := l.Linked; linked != nil {
		row.IncidentID, row.PeakErrorPct = linked.IncidentID, linked.PeakErrorPct
	}
	search := from
	if l.Linked == nil && start.Before(from) {
		search = start // 信号可能过了好一阵才记下，曲线从事件开始那里找起
	}
	if !tellsBroken(l, detail.What) {
		row.Metric = nil
	} else if span, ok := curveSpan(l, times, step, search, to, going); ok {
		row.Shape, row.Values, row.Peak, row.Usual = model.SpreadCurve, l.Values, span.peak, span.usual
		from, to, going = span.from, span.to, span.going
	}
	(rowSpan{&row}).set(from, to, going)
	return row
}

// tellsBroken 这一环画的曲线说明得了它坏没坏：从外面打开要多久说明不了打不开；内存只有出的就是内存、资源的事时才说明得了
func tellsBroken(l *model.ChainLane, w *aiops.IncidentWhat) bool {
	switch l.Type {
	case "external":
		return false
	case "pod":
		return w != nil && (w.Kind == aiops.WhatMemoryKilled || w.Kind == aiops.WhatMemoryFilling || w.Signal == aiops.SignalResource)
	case "node":
		return w != nil && (w.Signal == aiops.SignalResource || w.Signal == aiops.SignalNodePressure)
	}
	return true
}

// laneSpan 记下的起止：持续变差的有自己的开始时刻；开立时就在的跟着事件的开始；归并带出来的按那一起的
func laneSpan(l *model.ChainLane, detail *aiops.IncidentDetail, signals []aiops.MemberSignal, start, end time.Time, live bool) (time.Time, time.Time, bool) {
	if l.Linked != nil {
		for _, ref := range append(slices.Clone(detail.Impacted), rootRefs(detail)...) {
			if ref.IncidentID == l.Linked.IncidentID && ref.IncidentID != "" {
				if ref.EndedAt != nil {
					return ref.StartedAt, *ref.EndedAt, false
				}
				return ref.StartedAt, end, live
			}
		}
		for _, a := range detail.Impacts {
			if a.EntityKey == l.Entity.Key {
				return a.FirstSeen, a.LastSeen, live
			}
		}
		return start, end, live
	}
	from := time.Time{}
	for _, s := range signals {
		if s.EntityKey != l.Entity.Key {
			continue
		}
		at := s.FirstSeen
		if !s.Since.IsZero() && s.Since.Before(at) {
			at = s.Since
		}
		if from.IsZero() || at.Before(from) {
			from = at
		}
	}
	if from.IsZero() || !from.After(detail.CreatedAt.Add(time.Minute)) && from.After(start) {
		from = start // 开立那一刻就记下的：和事件一起开始，记下的时刻晚的那一点是确认要的时间
	}
	return from, end, live
}

func rootRefs(detail *aiops.IncidentDetail) []aiops.IncidentLinkRef {
	if detail.Root == nil {
		return nil
	}
	return []aiops.IncidentLinkRef{*detail.Root}
}

type badSpan struct {
	from, to    time.Time
	going       bool
	peak, usual *float64
}

// curveSpan 曲线上真的坏着的那一段；曲线看不出坏（没有数、没比平时高多少）时 ok 为假
func curveSpan(l *model.ChainLane, times []time.Time, step time.Duration, from, to time.Time, live bool) (badSpan, bool) {
	if l.Metric == nil || len(l.Values) != len(times) {
		return badSpan{}, false
	}
	first := 0
	for first < len(times) && times[first].Before(from.Add(-earlyCells*step)) {
		first++
	}
	var before []float64
	peak := -1.0
	for i, v := range l.Values {
		switch {
		case v == nil:
		case i < first:
			before = append(before, *v)
		case !times[i].After(to.Add(step)) && *v > peak:
			peak = *v
		}
	}
	usual := 0.0
	known := len(before) >= usualCells
	if known {
		slices.Sort(before)
		usual = before[len(before)/2]
	}
	rises := peak >= usual*minRise && peak > 0
	if l.Metric.Unit == "percent" {
		rises = peak-usual >= minRisePoints
	}
	if !rises {
		return badSpan{}, false
	}
	line, start, last, lastValue := usual+(peak-usual)*badShare, -1, -1, -1
	for i := first; i < len(l.Values); i++ {
		if v := l.Values[i]; v != nil {
			lastValue = i
			if *v > line && !times[i].After(to.Add(step)) {
				if start < 0 {
					start = i
				}
				last = i
			}
		}
	}
	if start < 0 {
		return badSpan{}, false
	}
	out := badSpan{from: times[start], to: times[last].Add(step), going: live && lastValue-last <= stillCells, peak: &peak}
	if known {
		out.usual = &usual
	}
	return out, true
}

// orderSpread 源头在前，其余按各自开始坏的先后；写上比源头晚多久，超出行数的只计个数
func orderSpread(s *model.ChainSpread) {
	slices.SortStableFunc(s.Rows, func(a, b model.SpreadRow) int {
		if (a.Role == model.SpreadSource) != (b.Role == model.SpreadSource) {
			if a.Role == model.SpreadSource {
				return -1
			}
			return 1
		}
		return compareText(a.From, b.From)
	})
	if len(s.Rows) == 0 {
		return
	}
	if len(s.Rows) > maxSpreadRows {
		s.More += len(s.Rows) - maxSpreadRows
		s.Rows = s.Rows[:maxSpreadRows]
	}
	root, _ := time.Parse(time.RFC3339, s.Rows[0].From)
	for i := range s.Rows[1:] {
		at, _ := time.Parse(time.RFC3339, s.Rows[i+1].From)
		late := int64(at.Sub(root) / time.Second)
		s.Rows[i+1].LateSeconds = &late
	}
}

func compareText(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func spreadRole(l *model.ChainLane) string {
	switch l.Role {
	case model.ChainRoleRoot, model.ChainRoleLinkedRoot:
		return model.SpreadSource
	}
	return model.SpreadDragged
}

func laneName(l *model.ChainLane) string {
	if l.Entity.Host != "" {
		return l.Entity.Host
	}
	return l.Entity.Name
}

// isDatabase 依赖行的下游不是服务：只有调用方记的耗时，平台没有单独检测它
func isDatabase(l *model.ChainLane) bool { return l.Type == "dependency" && l.Entity.Kind != "service" }

// spreadMarks 发布、发现、通知的时刻
func spreadMarks(c *model.IncidentChain, detail *aiops.IncidentDetail, notified time.Time) []model.SpreadMark {
	marks := []model.SpreadMark{}
	if r := detail.ExpectedRelease; r != nil {
		marks = append(marks, model.SpreadMark{Kind: model.SpreadMarkRelease, At: utc(r.At)})
	} else if s := c.Brief.Suspect; s != nil {
		marks = append(marks, model.SpreadMark{Kind: model.SpreadMarkRelease, At: s.At, Name: s.Name})
	}
	if !detail.CreatedAt.IsZero() {
		marks = append(marks, model.SpreadMark{Kind: model.SpreadMarkFound, At: utc(detail.CreatedAt)})
	}
	if !notified.IsZero() {
		marks = append(marks, model.SpreadMark{Kind: model.SpreadMarkNotified, At: utc(notified)})
	}
	return marks
}
