package sustained

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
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
	// ByMinute 真的从哪一刻坏起、好没好都知道（BadSpan）：按每分钟的数看着的，与单独慢的那个接口（按前后几份合计推的）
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
		if slices.ContainsFunc(out, func(f Finding) bool { return f.Service == tr.key && f.Kind == KindLatency }) {
			continue // 整个服务都慢了：说整个服务
		}
		// 整个服务刚好的时候，各接口那一刻钟里还留着前面慢的那些：没说过的要有新证据才说
		if _, e := tr.slowest(func(e *episode) bool {
			return e.confirmed && !e.quiet && !e.explained && (e.told || !e.held && !e.easing)
		}); e != nil {
			e.told = true
			out = append(out, tr.finding(KindLatency, e))
		}
	}
	slices.SortFunc(out, compareFindings)
	raiseTogether(out)
	return out
}
