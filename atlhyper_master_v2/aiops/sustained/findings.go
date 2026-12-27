package sustained

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// Finding 一个服务的一种持续变差
type Finding struct {
	Service string // 服务键
	Entity  string // 实体键
	Kind    Kind
	Risk    float64
	Since   time.Time
	// Many 最近几分钟失败的到了 ManyErrorsPercent（判断用的那个数；Usual.Now 是给人看的，见 failing_share.go）
	Many bool
	// Held 这一轮没有新证据：判不了（没有新数据），或在好转（没有新的坏的进来）
	Held   bool
	Usual  aiops.WorseThanUsual
	Reason string // 原因码（aiops.Reason*）
	Detail string
	// ModelDetail 交给模型的：同样的数，写明怎么比的
	ModelDetail string
	P99Ms       float64 // 现在的 P99（毫秒）
	// OwnFault 它调用的早就坏着、没再变差，它晚了一刻钟以上才坏：不是那一处带的，是它自己的事
	OwnFault bool
	// ByMinute 按每分钟的数看着的：真的从哪一刻坏起、好没好都知道（BadSpan）
	ByMinute bool
}

// findings 现在要报的，按实体与种类排好
func (c *clusterTrack) findings() []Finding {
	var out []Finding
	for _, tr := range c.tracks {
		for kind, e := range tr.kinds {
			if e = e.open(); e == nil || !e.confirmed || e.quiet || e.explained {
				continue
			}
			e.told = true
			out = append(out, tr.finding(Kind(kind), e))
		}
	}
	slices.SortFunc(out, compareFindings)
	raiseTogether(out)
	return out
}
