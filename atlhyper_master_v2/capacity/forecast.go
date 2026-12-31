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

// regress 各段共用一个斜率、各自一个截距的最小二乘（一段时就是普通的直线拟合）：段与段之间的落差不算进涨速。
// 能用来估斜率的点不够（自由度 < 1）、各段都只有一天或日期解析不了时 ok = false
func regress(segments ...[]model.CapacityPoint) (fit, bool) {
	var first time.Time
	type seg struct{ xs, ys []float64 }
	segs := make([]seg, 0, len(segments))
	n := 0
	for _, points := range segments {
		var sg seg
		for _, p := range points {
			d, err := time.Parse(dayLayout, p.Day)
			if err != nil {
				return fit{}, false
			}
			if first.IsZero() {
				first = d
			}
			sg.xs = append(sg.xs, d.Sub(first).Hours()/24)
			sg.ys = append(sg.ys, p.Value)
		}
		if len(sg.xs) > 0 {
			segs = append(segs, sg)
			n += len(sg.xs)
		}
	}
	df := n - len(segs) - 1
	if df < 1 {
		return fit{}, false
	}
	var sxx, sxy float64
	means := make([][2]float64, len(segs))
	for i, sg := range segs {
		var sx, sy float64
		for j := range sg.xs {
			sx += sg.xs[j]
			sy += sg.ys[j]
		}
		mx, my := sx/float64(len(sg.xs)), sy/float64(len(sg.xs))
		means[i] = [2]float64{mx, my}
		for j := range sg.xs {
			sxx += (sg.xs[j] - mx) * (sg.xs[j] - mx)
			sxy += (sg.xs[j] - mx) * (sg.ys[j] - my)
		}
	}
	if sxx == 0 {
		return fit{}, false
	}
	b := sxy / sxx
	var sse float64
	for i, sg := range segs {
		for j := range sg.xs {
			r := sg.ys[j] - (means[i][1] + b*(sg.xs[j]-means[i][0]))
			sse += r * r
		}
	}
	se := math.Sqrt(sse/float64(df)) / math.Sqrt(sxx)
	t := tQuantile90(df)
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

// liveReading 现在的实时读数（出处见 model.CapacityNowLive）
type liveReading struct {
	pct                      float64
	usedBytes, capacityBytes int64
}

// trend 每天的最大值按一次性的跳变分段之后
type trend struct {
	jumps []model.CapacityJump
	// segments 两次跳变之间的各段（涨速只在段内算）
	segments [][]model.CapacityPoint
	// unsettled 最后一次是往上跳、之后还没有数据：看不出是一次性的还是开始持续地涨
	unsettled bool
	// base 往后推的起点：最后一天的最大值；现在的实时读数与它差出一次跳变时取实时读数
	base float64
}

// trendOf 见 trend 与 model.CapacityParams.JumpMinPct。cumulative：用量是累积的（系统盘、存储卷），
// 今天的最大值与现在的读数差出一次跳变才说明搬走或删掉了数据；内存与申请量的日内高峰本来就比此刻高，不拿现在的读数判跳变
func trendOf(history []model.CapacityPoint, live *liveReading, p model.CapacityParams, cumulative bool) trend {
	tr := trend{jumps: []model.CapacityJump{}}
	n := len(history)
	if n == 0 {
		if live != nil {
			tr.base = live.pct
		}
		return tr
	}
	tr.base = history[n-1].Value
	diffs := make([]float64, n) // diffs[i] = 第 i 天比前一天；diffs[0] 不用
	abs := make([]float64, 0, n)
	for i := 1; i < n; i++ {
		diffs[i] = history[i].Value - history[i-1].Value
		abs = append(abs, math.Abs(diffs[i]))
	}
	threshold := math.Max(p.JumpMinPct, p.JumpFactor*median(abs))
	big := func(d float64) bool { return p.JumpMinPct > 0 && math.Abs(d) >= threshold }
	sameBig := func(i int, d float64) bool { return i >= 1 && i < n && big(diffs[i]) && (diffs[i] > 0) == (d > 0) }

	start := 0
	lastUp := false // 最后一天是一次往上的跳变
	for i := 1; i < n; i++ {
		// 连着两天往同一个方向大涨（大降）是持续的涨跌，不是一次性的跳变
		if !big(diffs[i]) || sameBig(i-1, diffs[i]) || sameBig(i+1, diffs[i]) {
			continue
		}
		tr.jumps = append(tr.jumps, model.CapacityJump{Day: history[i].Day, DeltaPct: round1(diffs[i])})
		tr.segments = append(tr.segments, history[start:i])
		start = i
		lastUp = i == n-1 && diffs[i] > 0
	}
	tr.segments = append(tr.segments, history[start:])
	tr.unsettled = lastUp

	if live != nil && cumulative {
		d := live.pct - history[n-1].Value
		if big(d) {
			// 今天的最大值之后，现在的读数又差出一次跳变：往后推从现在起算。降下来的说明那次上跳已经过去；又往上的还看不出来
			tr.jumps = append(tr.jumps, model.CapacityJump{Day: history[n-1].Day, DeltaPct: round1(d), Live: true})
			tr.base = live.pct
			tr.unsettled = d > 0
		}
	}
	return tr
}

// median 中位数；空的为 0
func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	v := append([]float64(nil), values...)
	sort.Float64s(v)
	if len(v)%2 == 1 {
		return v[len(v)/2]
	}
	return (v[len(v)/2-1] + v[len(v)/2]) / 2
}

// forecastOf 由每天的最大值（百分比）算一行预测与往后推的曲线；today 是计算当天（UTC）；
// live 是现在的实时读数（没有为 nil，「现在」取最后一天的最大值）
func forecastOf(item model.CapacityForecast, history []model.CapacityPoint, today time.Time, p model.CapacityParams, live *liveReading) model.CapacityForecastDetail {
	detail := model.CapacityForecastDetail{History: history, Projection: []model.CapacityProjectionPoint{}, AlertLine: p.AlertPct}
	if isDataDisk(item.Kind) {
		detail.AlertLine = 100 - model.DataDiskWarnLeftPct
	}
	item.Days = len(history)
	item.NowSource = model.CapacityNowDailyMax
	if len(history) > 0 {
		item.NowPct = round1(history[len(history)-1].Value)
	}
	if live != nil {
		item.NowPct, item.NowSource = round1(live.pct), model.CapacityNowLive
		if live.capacityBytes > 0 {
			item.UsedBytes, item.CapacityBytes = live.usedBytes, live.capacityBytes
		}
	}
	tr := trendOf(history, live, p, isDisk(item.Kind) || item.Kind == model.CapacityKindVolume)
	if isDataDisk(item.Kind) && climbsAndDrops(history, tr, item.NowPct) {
		tr.segments, tr.unsettled = [][]model.CapacityPoint{history}, false // 看来回之后一共涨了多少
	}
	item.Jumps = tr.jumps
	item.Eta = model.CapacityEta{State: model.CapacityEtaInsufficient}
	item.Tone = ""
	full := fullLine(item.Kind, p)
	item.FullPct = full
	base := round1(tr.base)

	f, ok := regress(tr.segments...)
	switch {
	case item.NowPct >= full:
		item.Eta = model.CapacityEta{State: model.CapacityEtaAlready}
	case len(history) < p.MinDays:
		// 数据不够：不预测（也不给每周涨多少）
	case tr.unsettled:
		item.Eta = model.CapacityEta{State: model.CapacityEtaAfterJump}
	case !ok:
		// 跳变把数据切得太碎，段内的天数不够估涨速：同样算数据不够
	case round1(f.slope*7) <= 0 || (full-base)/f.slope > maxEtaDays:
		// 在降、持平（用量不变时浮点误差会给出极小的正斜率），或要很多年才满：都算不会满
		weekly := round1(f.slope * 7)
		item.WeeklyGrowthPct = &weekly
		item.Eta = model.CapacityEta{State: model.CapacityEtaNever}
	default:
		weekly := round1(f.slope * 7)
		item.WeeklyGrowthPct = &weekly
		left := math.Max(full-base, 0)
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
				Value: clampPct(base+f.slope*x, full),
				Low:   clampPct(base+math.Max(f.low, 0)*x, full),
				High:  clampPct(base+f.high*x, full),
			})
		}
	}
	item.Tone = toneOf(item, p)
	detail.Item = item
	return detail
}

// toneOf 已经满了或很快会满：紧急；一个月内会满或已经用到告警线：要处理
func toneOf(item model.CapacityForecast, p model.CapacityParams) string {
	if isDataDisk(item.Kind) { // 与节点页、检测同一个判断
		if tone := model.ToneOfLevel(model.DataDiskLevel(100-item.NowPct, item.Eta.Days)); tone != model.ToneOK {
			return string(tone)
		}
		return ""
	}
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

// etaRank 列表的顺序：已经满了 → 天数少的 → 不会满 → 数据不够 / 刚跳上去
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
