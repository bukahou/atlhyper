package capacity

import (
	"math"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

// fullLine 用到多少算满：节点系统盘按参数（kubelet 默认的驱逐线），其余种类按 100%
func fullLine(kind string, p model.CapacityParams) float64 {
	if kind == model.CapacityKindNodeDisk && p.DiskFullPct > 0 {
		return p.DiskFullPct
	}
	return 100
}

const dayLayout = "2006-01-02"

// mergeHistory 把新取到的每天最大值并进已有的历史：同一天取较大的；只留 today 往前 keepDays 天
func mergeHistory(old []model.CapacityPoint, fresh []model.CapacityPoint, today time.Time, keepDays int) []model.CapacityPoint {
	byDay := make(map[string]float64, len(old)+len(fresh))
	for _, p := range append(append([]model.CapacityPoint{}, old...), fresh...) {
		if v, ok := byDay[p.Day]; !ok || p.Value > v {
			byDay[p.Day] = p.Value
		}
	}
	oldest := today.AddDate(0, 0, -(keepDays - 1)).Format(dayLayout)
	out := make([]model.CapacityPoint, 0, len(byDay))
	for day, v := range byDay {
		if day >= oldest {
			out = append(out, model.CapacityPoint{Day: day, Value: v})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out
}

// fit 最小二乘直线 y = a + b·x（x 是离第一天的天数）与斜率的 80% 区间
type fit struct {
	slope, low, high float64
}

// regress 点数不到 3 个或日期解析不了时 ok = false
func regress(history []model.CapacityPoint) (fit, bool) {
	n := len(history)
	if n < 3 {
		return fit{}, false
	}
	first, err := time.Parse(dayLayout, history[0].Day)
	if err != nil {
		return fit{}, false
	}
	xs := make([]float64, n)
	var sx, sy float64
	for i, p := range history {
		d, err := time.Parse(dayLayout, p.Day)
		if err != nil {
			return fit{}, false
		}
		xs[i] = d.Sub(first).Hours() / 24
		sx += xs[i]
		sy += p.Value
	}
	mx, my := sx/float64(n), sy/float64(n)
	var sxx, sxy float64
	for i, p := range history {
		sxx += (xs[i] - mx) * (xs[i] - mx)
		sxy += (xs[i] - mx) * (p.Value - my)
	}
	if sxx == 0 {
		return fit{}, false
	}
	b := sxy / sxx
	a := my - b*mx
	var sse float64
	for i, p := range history {
		r := p.Value - (a + b*xs[i])
		sse += r * r
	}
	se := math.Sqrt(sse/float64(n-2)) / math.Sqrt(sxx)
	t := tQuantile90(n - 2)
	return fit{slope: b, low: b - t*se, high: b + t*se}, true
}

// tQuantile90 t 分布的 0.9 分位（双侧 80% 区间）；点少时比正态的 1.2816 宽
func tQuantile90(df int) float64 {
	table := []struct {
		df int
		t  float64
	}{{1, 3.078}, {2, 1.886}, {3, 1.638}, {4, 1.533}, {5, 1.476}, {6, 1.440}, {7, 1.415}, {8, 1.397}, {9, 1.383},
		{10, 1.372}, {12, 1.356}, {15, 1.341}, {20, 1.325}, {25, 1.316}, {30, 1.310}}
	for _, row := range table {
		if df <= row.df {
			return row.t
		}
	}
	return 1.2816
}

// maxEtaDays 预计用完的天数超过这个就算「不会满」：十年后的线性外推没有意义，换算日期也会溢出
const maxEtaDays = 3650

// forecastOf 由每天的最大值（百分比）算一行预测与往后推的曲线；today 是计算当天（UTC）
func forecastOf(item model.CapacityForecast, history []model.CapacityPoint, today time.Time, p model.CapacityParams) model.CapacityForecastDetail {
	detail := model.CapacityForecastDetail{History: history, Projection: []model.CapacityProjectionPoint{}, AlertLine: p.AlertPct}
	item.Days = len(history)
	if len(history) > 0 {
		item.NowPct = round1(history[len(history)-1].Value)
	}
	item.Eta = model.CapacityEta{State: model.CapacityEtaInsufficient}
	item.Tone = ""
	full := fullLine(item.Kind, p)
	item.FullPct = full

	f, ok := regress(history)
	switch {
	case item.NowPct >= full:
		item.Eta = model.CapacityEta{State: model.CapacityEtaAlready}
	case len(history) < p.MinDays || !ok:
		// 数据不够：不预测（也不给每周涨多少）
	case round1(f.slope*7) <= 0 || (full-item.NowPct)/f.slope > maxEtaDays:
		// 在降、持平（用量不变时浮点误差会给出极小的正斜率），或要很多年才满：都算不会满
		weekly := round1(f.slope * 7)
		item.WeeklyGrowthPct = &weekly
		item.Eta = model.CapacityEta{State: model.CapacityEtaNever}
	default:
		weekly := round1(f.slope * 7)
		item.WeeklyGrowthPct = &weekly
		left := full - item.NowPct
		days := round1(left / f.slope)
		item.Eta = model.CapacityEta{State: model.CapacityEtaDays, Days: &days, Earliest: dayAfter(today, left/f.high)}
		if f.low > 0 && left/f.low <= maxEtaDays {
			item.Eta.Latest = dayAfter(today, left/f.low)
		}
		detail.FullAt = dayAfter(today, left/f.slope)
		for d := 1; d <= p.HorizonDays; d++ {
			x := float64(d)
			detail.Projection = append(detail.Projection, model.CapacityProjectionPoint{
				Day:   today.AddDate(0, 0, d).Format(dayLayout),
				Value: clampPct(item.NowPct+f.slope*x, full),
				Low:   clampPct(item.NowPct+math.Max(f.low, 0)*x, full),
				High:  clampPct(item.NowPct+f.high*x, full),
			})
		}
	}
	item.Tone = toneOf(item, p)
	detail.Item = item
	return detail
}

// toneOf 已经满了或很快会满：紧急；一个月内会满或已经用到告警线：要处理
func toneOf(item model.CapacityForecast, p model.CapacityParams) string {
	switch {
	case item.Eta.State == model.CapacityEtaAlready:
		return "crit"
	case item.Eta.State == model.CapacityEtaDays && *item.Eta.Days <= float64(p.CritDays):
		return "crit"
	case item.Eta.State == model.CapacityEtaDays && *item.Eta.Days <= float64(p.WarnDays), item.NowPct >= p.AlertPct:
		return "warn"
	}
	return ""
}

// etaRank 列表的顺序：已经满了 → 天数少的 → 不会满 → 数据不够
func etaRank(f model.CapacityForecast) (int, float64) {
	switch f.Eta.State {
	case model.CapacityEtaAlready:
		return 0, 0
	case model.CapacityEtaDays:
		return 1, *f.Eta.Days
	case model.CapacityEtaNever:
		return 2, -f.NowPct
	}
	return 3, -f.NowPct
}

func sortForecasts(items []model.CapacityForecast) {
	sort.SliceStable(items, func(i, j int) bool {
		ri, vi := etaRank(items[i])
		rj, vj := etaRank(items[j])
		if ri != rj {
			return ri < rj
		}
		if vi != vj {
			return vi < vj
		}
		return items[i].Key < items[j].Key
	})
}

func dayAfter(today time.Time, days float64) string {
	return today.AddDate(0, 0, int(math.Ceil(days))).Format(dayLayout)
}

func clampPct(v, full float64) float64 {
	return round1(math.Max(0, math.Min(full, v)))
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
