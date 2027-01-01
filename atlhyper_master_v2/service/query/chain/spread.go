package chain

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 「怎么传开的」：一处一行，每一处从它自己开始坏的时刻到好了的时刻。发现的时刻（信号第一次记下）总晚一点，
// 窗口统计要过一阵才降下来，都不能当成坏着的那一段：有曲线的按曲线定，没有的按事件记下的起止

// maxSpreadRows 最多几行，其余只写个数
const maxSpreadRows = 8

// replicaKinds 坏的是副本：画「还能用几个」的一段，不拿内存、耗时这些不相干的曲线顶上
var replicaKinds = map[string]bool{aiops.WhatContainer: true, aiops.WhatRestarted: true, aiops.WhatNewVersion: true, aiops.WhatEvent: true, aiops.WhatUnavailable: true, aiops.WhatNoPods: true, aiops.WhatRollout: true}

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
		own.setParts(ownParts(detail, nil, end), live)
		s.Rows = append(s.Rows, *own.row)
	}
	for i := range c.Lanes {
		l := &c.Lanes[i]
		switch {
		case l.Blamed != nil:
			continue // 源头那一行另写（blamedRow）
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
		row := model.SpreadRow{Name: detail.SubjectName, Type: detail.SubjectType, Service: subjectService(detail), Role: model.SpreadSource, Shape: model.SpreadBand, Values: []*float64{}}
		(rowSpan{&row}).setParts(ownParts(detail, nil, end), live)
		s.Rows = append(s.Rows, row)
	}
	s.Rows = withBlamedRow(c, s.Rows, detail.Blamed, start, end, live)
	sameSite(s.Rows)
	orderSpread(&s, entriesLast(detail))
	markTogether(&s, detail)
	c.Spread = s
}

// sameSite 从外面打开的那一行与源头是同一个网址、运行时那一行就是源头服务自己的：说的是同一处坏了，不算被它带坏的
func sameSite(rows []model.SpreadRow) {
	same := map[string]string{"external": "ingress", "runtime": "service"}
	sources := map[string]bool{}
	for _, r := range rows {
		if r.Role == model.SpreadSource {
			sources[r.Type+" "+r.Name] = true
		}
	}
	for i := range rows {
		if of := same[rows[i].Type]; of != "" && sources[of+" "+rows[i].Name] {
			rows[i].Role = model.SpreadSource
		}
	}
}

// rowSpan 一行的起止
type rowSpan struct{ row *model.SpreadRow }

// setParts 坏着的各段；live 时最后一段还没完
func (r rowSpan) setParts(parts []timeSpan, live bool) {
	r.row.Bad = make([]model.SpreadSpan, len(parts))
	for i, p := range parts {
		end := utc(p.to)
		r.row.Bad[i] = model.SpreadSpan{From: utc(p.from), To: &end}
	}
	last := &r.row.Bad[len(parts)-1]
	if live {
		last.To = nil
	}
	r.row.From, r.row.To = r.row.Bad[0].From, last.To
}

// subjectRow 坏的是工作负载的副本：几个副本合成一行，写断了几个（一个都没断的，页面写坏的是什么、不拿「还能用几个」当坏掉的数）；
// 坏的不是副本、不知道有几个的为 nil
func subjectRow(c *model.IncidentChain, detail *aiops.IncidentDetail) *rowSpan {
	w := detail.What
	if w == nil || w.Replicas == nil || !replicaKinds[w.Kind] {
		return nil
	}
	row := &model.SpreadRow{Name: detail.SubjectName, Type: detail.SubjectType, Service: subjectService(detail), Role: model.SpreadSource, Shape: model.SpreadBand, Values: []*float64{},
		Replicas: &model.SpreadReplicas{Desired: w.Replicas.Desired, Down: w.Replicas.Down, NewVersionDown: w.Kind == aiops.WhatNewVersion}}
	for i := range c.Lanes {
		if l := &c.Lanes[i]; l.Linked == nil && (l.Role == model.ChainRoleRoot || l.Role == model.ChainRoleLocalRoot) {
			row.Lane = l.Key
			break
		}
	}
	return &rowSpan{row}
}

func laneRow(l *model.ChainLane, detail *aiops.IncidentDetail, signals []aiops.MemberSignal, times []time.Time, step time.Duration, start, end time.Time, live bool) model.SpreadRow {
	row := model.SpreadRow{Lane: l.Key, Name: laneName(l), Type: l.Type, Service: laneService(&l.Entity), Role: spreadRole(l), Shape: model.SpreadBand, Metric: l.Metric, Values: []*float64{}, Failures: l.ProbeFailures}
	recorded, going := laneParts(l, detail, signals, times, start, end, live)
	from, to := recorded[0].from, recorded[len(recorded)-1].to
	if linked := l.Linked; linked != nil {
		row.IncidentID, row.PeakErrorPct = linked.IncidentID, linked.PeakErrorPct
	}
	search := from
	if l.Linked == nil && start.Before(from) {
		search = start // 信号可能过了好一阵才记下，曲线从事件开始那里找起
	}
	if !tellsBroken(l, detail.What) {
		row.Metric = nil
	} else if span, ok := curveSpan(l, times, step, search, to, going, saidUsual(l, detail.What)); ok {
		row.Shape, row.Values, row.Peak, row.Usual = model.SpreadCurve, l.Values, span.peak, span.usual
		switch {
		case isOwn(l, detail):
			(rowSpan{&row}).setParts(ownParts(detail, span.parts, end), live)
		case len(recorded) > 1:
			(rowSpan{&row}).setParts(splitByCurve(recorded, span.parts), going)
		default:
			(rowSpan{&row}).setParts(span.parts, span.going)
		}
		return row
	}
	if isOwn(l, detail) {
		(rowSpan{&row}).setParts(ownParts(detail, nil, end), live)
		return row
	}
	(rowSpan{&row}).setParts(recorded, going)
	return row
}

// saidUsual 源头画的就是标题里那个数时，平时多少也用标题那一个：两处同一个数，开始前那一小段已经在变坏时也不当成平时
func saidUsual(l *model.ChainLane, w *aiops.IncidentWhat) *float64 {
	if w == nil || w.Number == nil || l.Metric == nil || l.Linked != nil || l.Type != "service" || l.Metric.Unit != string(w.Number.Unit) || spreadRole(l) != model.SpreadSource {
		return nil
	}
	return w.Number.Usual
}

// tellsBroken 这一环画的曲线说明得了它坏没坏：从外面打开要多久说明不了打不开；内存只有出的就是内存、资源的事时才说明得了
func tellsBroken(l *model.ChainLane, w *aiops.IncidentWhat) bool {
	switch l.Type {
	case "external":
		return false
	case "service": // 慢的只是一个接口时，整个服务的曲线看不出来
		return w == nil || !w.OnlyOperation || l.Linked != nil || spreadRole(l) != model.SpreadSource
	case "pod":
		return w != nil && (w.Kind == aiops.WhatMemoryKilled || w.Kind == aiops.WhatMemoryFilling || w.Signal == aiops.SignalResource)
	case "node":
		return w != nil && (w.Signal == aiops.SignalResource || w.Signal == aiops.SignalNodePressure)
	}
	return true
}

// laneParts 记下的坏着的各段（至少一段）与是不是还没好：归并带出来的按那一起的，它坏过几次就是几段；别的只有一段 ——
// 持续变差的有自己的开始时刻，开立时就在的跟着事件的开始
func laneParts(l *model.ChainLane, detail *aiops.IncidentDetail, signals []aiops.MemberSignal, times []time.Time, start, end time.Time, live bool) ([]timeSpan, bool) {
	if l.Linked != nil {
		for _, ref := range append(slices.Clone(detail.Impacted), rootRefs(detail)...) {
			if ref.IncidentID == l.Linked.IncidentID && ref.IncidentID != "" {
				return linkedParts(ref, times, end, live)
			}
		}
		for _, a := range detail.Impacts {
			if a.EntityKey == l.Entity.Key {
				return []timeSpan{{a.FirstSeen, a.LastSeen}}, live
			}
		}
		return []timeSpan{{start, end}}, live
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
	return []timeSpan{{from, end}}, live
}

func rootRefs(detail *aiops.IncidentDetail) []aiops.IncidentLinkRef {
	if detail.Root == nil {
		return nil
	}
	return []aiops.IncidentLinkRef{*detail.Root}
}

// orderSpread 源头在前，其余按各自开始坏的先后；写上比源头晚多久，超出行数的只计个数
func orderSpread(s *model.ChainSpread, last func(a, b string) int) {
	slices.SortStableFunc(s.Rows, func(a, b model.SpreadRow) int {
		if (a.Role == model.SpreadSource) != (b.Role == model.SpreadSource) {
			if a.Role == model.SpreadSource {
				return -1
			}
			return 1
		}
		if len(s.Rows) > maxSpreadRows { // 装不下时入口往后排
			if c := last(a.Type, b.Type); c != 0 {
				return c
			}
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
