package sloview

import (
	"math"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/slo"
)

// historyPoint 一个时刻、一个后端服务的统计（合并前）
type historyPoint struct {
	at        time.Time
	total     float64 // 请求数；没有时按 RPS 作权重
	avail     float64 // 0–100
	errorRate float64 // 0–100
	p95, p99  float64
	rps       float64
}

func (p historyPoint) weight() float64 {
	if p.total > 0 {
		return p.total
	}
	return p.rps
}

// buildHistory 入口的历史：按时间从早到晚，同一时刻的多个后端服务合成一点（请求量相加，其余按请求数加权）；
// 每点的错误预算 = 从这段时间开始到这一点为止的剩余预算（与入口列表按整段算的那个数一致），不是这一格单独算
func buildHistory(points []historyPoint, availTarget float64) []model.SLODomainHistoryItem {
	merged := map[int64]*historyPoint{}
	var order []int64
	for _, p := range points {
		key := p.at.Unix()
		m, ok := merged[key]
		if !ok {
			cp := p
			merged[key] = &cp
			order = append(order, key)
			continue
		}
		mergeInto(m, p)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })

	out := make([]model.SLODomainHistoryItem, 0, len(order))
	var cumWeight, cumBad float64
	for _, key := range order {
		p := merged[key]
		w := p.weight()
		cumWeight += w
		cumBad += w * (100 - p.avail) / 100
		budget := 100.0 // 曲线上还没有请求的那几点：预算没有消耗
		if cumWeight > 0 {
			budget = slo.CalculateErrorBudget(int64(math.Round(cumWeight)), int64(math.Round(cumBad)), availTarget).RemainingPct
		}
		out = append(out, model.SLODomainHistoryItem{
			Timestamp:    p.at.UTC().Format(time.RFC3339),
			Availability: p.avail,
			P95Latency:   int(p.p95),
			P99Latency:   int(p.p99),
			RPS:          p.rps,
			ErrorRate:    p.errorRate,
			ErrorBudget:  budget,
		})
	}
	return out
}

// mergeInto 把同一时刻另一个后端服务的统计并进来
func mergeInto(m *historyPoint, p historyPoint) {
	wm, wp := m.weight(), p.weight()
	w := wm + wp
	if w > 0 {
		m.avail = (m.avail*wm + p.avail*wp) / w
		m.errorRate = (m.errorRate*wm + p.errorRate*wp) / w
		m.p95 = (m.p95*wm + p.p95*wp) / w
		m.p99 = (m.p99*wm + p.p99*wp) / w
	}
	m.total += p.total
	m.rps += p.rps
}
