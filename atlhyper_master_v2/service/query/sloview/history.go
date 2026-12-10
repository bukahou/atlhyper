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

// mergeByTime 同一时刻的多个后端服务合成一点（请求量相加，其余按请求数加权），按时间从早到晚
func mergeByTime(points []historyPoint) []*historyPoint {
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
	out := make([]*historyPoint, len(order))
	for i, key := range order {
		out[i] = merged[key]
	}
	return out
}

// stepOf 一格多长：相邻两格开头之差的最小值；只有一格时为 0
func stepOf(buckets []*historyPoint) time.Duration {
	var step time.Duration
	for i := 1; i < len(buckets); i++ {
		if d := buckets[i].at.Sub(buckets[i-1].at); d > 0 && (step == 0 || d < step) {
			step = d
		}
	}
	return step
}

// rollingBudget 预算曲线：每一格结束时（最后一格是现在）往回看一个目标窗口（window）的剩余预算 —— 滚动的，与表里的预算同一个口径；
// 查看窗口只决定看哪一段：[viewStart, now] 里的各点，加上开头之前最近的一点（时刻记成 viewStart，曲线从查看窗口的开头画起）。
// nowBudget 是表里按目标窗口算好的那个数：有时最后一点（现在）就用它，两处一致；目标窗口这一轮没采到时为 nil，不编。
// 历史只有 Agent 保留的那么长：窗口伸到历史开头之前的那几点只算得到有的那一段
func rollingBudget(points []historyPoint, window time.Duration, availTarget float64, viewStart, now time.Time, nowBudget *float64) []model.SLODomainHistoryItem {
	buckets := mergeByTime(points)
	step := stepOf(buckets)
	type rolled struct {
		end  time.Time
		item model.SLODomainHistoryItem
	}
	all := make([]rolled, 0, len(buckets))
	for i, p := range buckets {
		end := p.at.Add(step)
		if end.After(now) || step == 0 {
			end = now
		}
		var weight, bad float64
		for j := i; j >= 0 && !buckets[j].at.Before(end.Add(-window)); j-- {
			w := buckets[j].weight()
			weight += w
			bad += w * (100 - buckets[j].avail) / 100
		}
		budget := 100.0 // 窗口里没有请求：预算没有消耗
		if weight > 0 {
			budget = slo.CalculateErrorBudget(int64(math.Round(weight)), int64(math.Round(bad)), availTarget).RemainingPct
		}
		all = append(all, rolled{end: end, item: model.SLODomainHistoryItem{
			Availability: p.avail, P95Latency: int(p.p95), P99Latency: int(p.p99), RPS: p.rps, ErrorRate: p.errorRate, ErrorBudget: budget,
		}})
	}

	out := []model.SLODomainHistoryItem{}
	for i, r := range all {
		switch {
		case r.end.After(viewStart):
		case i+1 < len(all) && !all[i+1].end.After(viewStart):
			continue // 开头之前、又不是最近的那一点
		default:
			r.end = viewStart
		}
		r.item.Timestamp = r.end.UTC().Format(time.RFC3339)
		out = append(out, r.item)
	}
	if nowBudget != nil {
		stamp := now.UTC().Format(time.RFC3339)
		if n := len(out); n > 0 && out[n-1].Timestamp == stamp {
			out[n-1].ErrorBudget = *nowBudget
		} else {
			// 最近几格没有数据：现在这一点只有预算（与表里同一个数），其余读数沿用最后一格
			last := model.SLODomainHistoryItem{}
			if n > 0 {
				last = out[n-1]
			}
			last.Timestamp, last.ErrorBudget = stamp, *nowBudget
			out = append(out, last)
		}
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
