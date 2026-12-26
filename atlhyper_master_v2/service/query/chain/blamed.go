package chain

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// blamed.go 多出来的时间或失败都花在同一个数据库、集群外面的地址上：链上它是源头那一环。
// 它自己没有单独的检测，按调用它的一侧记的写

// WithBlamed 把那一处排成源头，这一起原本的「源头」一环改叫这一起的起点（须在 WithLinked 之后、MarkEmpty 之前调用）。
// 链上没有它的（外部地址不在调用关系里、那一段没取到调用）补一行，没有曲线
func WithBlamed(c *model.IncidentChain, detail *aiops.IncidentDetail) {
	b := detail.Blamed
	if b == nil || len(c.Timestamps) == 0 {
		return
	}
	i := slices.IndexFunc(c.Lanes, func(l model.ChainLane) bool { return isBlamed(&l, b) })
	var lane model.ChainLane
	if i >= 0 {
		lane = c.Lanes[i]
		c.Lanes = slices.Delete(c.Lanes, i, i+1)
	} else {
		via := ""
		if id, ok := aiops.ParseServiceKey(detail.Subject); ok {
			via = apm.ServiceNodeID(id.Namespace, id.Name, id.Env)
		}
		lane = dependencyLane(model.ChainEntity{Key: b.EntityKey(), Kind: b.Kind, Name: b.Name, Present: true}, via, len(c.Timestamps))
		lane.Reason = model.ChainReasonNoHistory
	}
	_, _, index := axisOf(c)
	lane.Role, lane.Blamed, lane.OnsetIndex = model.ChainRoleRoot, b, index(b.Since)
	for i := range c.Lanes {
		if c.Lanes[i].Role == model.ChainRoleRoot {
			c.Lanes[i].Role = model.ChainRoleLocalRoot
		}
	}
	c.Lanes = append([]model.ChainLane{lane}, c.Lanes...)
}

func isBlamed(l *model.ChainLane, b *aiops.DependencyBlame) bool {
	return l.Type == "dependency" && l.Entity.Kind == b.Kind && l.Entity.Name == b.Name
}

// blamedRow 「怎么传开的」里那一处的一行：从什么时候坏到什么时候按这一起的起止画
func blamedRow(c *model.IncidentChain, b *aiops.DependencyBlame, start, end time.Time, live bool) model.SpreadRow {
	row := model.SpreadRow{Name: b.Name, Type: b.Kind, Role: model.SpreadSource, Shape: model.SpreadBand, Values: []*float64{}}
	if i := slices.IndexFunc(c.Lanes, func(l model.ChainLane) bool { return isBlamed(&l, b) }); i >= 0 {
		row.Lane = c.Lanes[i].Key
	}
	if b.Failing {
		row.PeakErrorPct = &b.NowErrorPct
	}
	(rowSpan{&row}).setParts([]timeSpan{{start, end}}, live)
	return row
}

// withBlamedRow 那一处是源头，其余的都是跟着坏的；不是哪一处带的原样返回
func withBlamedRow(c *model.IncidentChain, rows []model.SpreadRow, b *aiops.DependencyBlame, start, end time.Time, live bool) []model.SpreadRow {
	if b == nil {
		return rows
	}
	for i := range rows {
		rows[i].Role = model.SpreadDragged
	}
	return append(rows, blamedRow(c, b, start, end, live))
}

// whyBlamed 「为什么说是它」：现在与平时各多少；只看得到一个调用方时写清可能是它自己的查询
func whyBlamed(l *model.ChainLane) *model.EvidenceWhy {
	b := l.Blamed
	code := insight.CodeWhyBlamedSlow
	switch {
	case b.Failing && b.OnlyCaller():
		code = insight.CodeWhyBlamedFailingOnly
	case b.Failing:
		code = insight.CodeWhyBlamedFailing
	case b.OnlyCaller():
		code = insight.CodeWhyBlamedSlowOnly
	}
	return &model.EvidenceWhy{Tone: model.ToneCrit, Source: "rules", Phrase: model.NewPhrase(code, map[string]any{
		"via": l.ViaName, "viaEnv": l.ViaEnvironment, "nowMs": b.NowMs, "usualMs": b.UsualMs, "nowPct": b.NowErrorPct, "usualPct": b.UsualErrorPct, "callers": b.Callers, "worse": b.Worse,
	})}
}
