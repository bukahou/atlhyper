package chain

import (
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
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
		lane = dependencyLane(blamedEntity(b), via, len(c.Timestamps))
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
	return l.Type == "dependency" && l.Entity.Key == blamedEntity(b).Key
}

// blamedEntity 那一处在链上的实体。数据库与调用关系里的同一个编号（没有库名时也带冒号）；
// 外部地址的主机名不写进键：键人人看得到，主机名要链路权限
func blamedEntity(b *aiops.DependencyBlame) model.ChainEntity {
	if b.Kind != aiops.SharedDatabase {
		return model.ChainEntity{Key: aiops.EntityKey("", kindOutside, "source"), Kind: kindOutside, Name: b.Name, Present: true}
	}
	name := b.Name
	if !strings.Contains(name, ":") {
		name = apm.DatabaseNodeID(name, "")
	}
	return model.ChainEntity{Key: aiops.EntityKey("", b.Kind, name), Kind: b.Kind, Name: name, Present: true}
}

// kindOutside 集群外面的一个地址。不叫 external：那是从外面打开我们的网址的一行
const kindOutside = "outside"

// blamedRow 「怎么传开的」里那一处的一行：从什么时候坏到什么时候按这一起的起止画
func blamedRow(c *model.IncidentChain, b *aiops.DependencyBlame, start, end time.Time, live bool) model.SpreadRow {
	row := model.SpreadRow{Name: b.Shared().Title(), Type: blamedEntity(b).Kind, Role: model.SpreadSource, Shape: model.SpreadBand, Values: []*float64{}}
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
	code := phrases.CodeWhyBlamedSlow
	switch {
	case b.Failing && b.OnlyCaller():
		code = phrases.CodeWhyBlamedFailingOnly
	case b.Failing:
		code = phrases.CodeWhyBlamedFailing
	case b.OnlyCaller():
		code = phrases.CodeWhyBlamedSlowOnly
	}
	return &model.EvidenceWhy{Tone: model.ToneCrit, Source: "rules", Phrase: model.NewPhrase(code, map[string]any{
		"via": l.ViaName, "viaEnv": l.ViaEnvironment, "nowMs": b.NowMs, "usualMs": b.UsualMs, "nowPct": b.NowErrorPct, "usualPct": b.UsualErrorPct, "callers": b.Callers, "worse": b.Worse,
	})}
}
