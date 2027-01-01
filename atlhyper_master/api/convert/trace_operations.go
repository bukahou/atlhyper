package convert

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

const (
	// maxTraceOperations 接口清单最多列几个（占用时间多的）
	maxTraceOperations = 500
	// latencyBars 一个接口的耗时分布最多画几根柱子
	latencyBars = 14
	// slowQuantile 分布里从哪里起算慢的：与清单上「慢的」那一列同一个分位
	slowQuantile = 0.95
)

// operationSorts 接口清单能按哪一列排（大的在前）；空 = 一共占了多少时间
var operationSorts = map[string]func(o *model.TraceOperation) float64{
	"":         func(o *model.TraceOperation) float64 { return o.TotalMs },
	"requests": func(o *model.TraceOperation) float64 { return float64(o.Requests) },
	"p50":      func(o *model.TraceOperation) float64 { return o.P50Ms },
	"p95":      func(o *model.TraceOperation) float64 { return o.P95Ms },
	"errors":   func(o *model.TraceOperation) float64 { return o.ErrorPct },
}

// OperationSort 按哪一列排认不认得
func OperationSort(by string) bool { return operationSorts[by] != nil }

// TraceOperations 接口清单：scope 里的各行，按 by 那一列大的在前（见 operationSorts），一样大的占用时间多的在前。
// usual 是各服务平时最慢到多少毫秒（没有的不分快慢）
func TraceOperations(rows []apm.OperationStats, scope apm.ServiceScope, metered model.MeteredIndex, usual map[apm.ServiceRef]float64, by string) *model.TraceOperations {
	out := &model.TraceOperations{Operations: []model.TraceOperation{}}
	total, most := 0.0, 0.0
	for i := range rows {
		o := &rows[i]
		if o.SpanCount <= 0 || !scope.Matches(o.Namespace, o.Environment) {
			continue
		}
		ref := apm.ServiceRef{Namespace: o.Namespace, Name: o.ServiceName, Environment: o.Environment}
		requests := apm.Estimated(o.SpanCount, o.Weight)
		row := model.TraceOperation{Service: o.ServiceName, Namespace: o.Namespace, Environment: o.Environment, Name: o.OperationName, Requests: requests,
			ErrorPct: errorPercent(1 - o.SuccessRate), P50Ms: o.P50Ms, P95Ms: o.P95Ms, TotalMs: apm.RoundTo(o.AvgDurationMs*float64(requests), 2), Sampling: model.SamplingOf(o.Weight, metered[ref])}
		if ms, known := usual[ref]; known {
			row.UsualMs, row.Slow = &ms, o.P95Ms > ms
		}
		if o.ErrorCount > 0 {
			out.Failed++
		}
		if row.Slow {
			out.Slow++
		}
		total, most = total+row.TotalMs, max(most, row.TotalMs)
		out.Operations = append(out.Operations, row)
	}
	of := operationSorts[by]
	slices.SortFunc(out.Operations, func(a, b model.TraceOperation) int {
		return cmp.Or(cmp.Compare(of(&b), of(&a)), cmp.Compare(b.TotalMs, a.TotalMs), strings.Compare(a.Service, b.Service), strings.Compare(a.Namespace, b.Namespace),
			strings.Compare(a.Environment, b.Environment), strings.Compare(a.Name, b.Name))
	})
	out.Total, out.Services = len(out.Operations), servicesOfOperations(out.Operations)
	out.Operations = out.Operations[:min(out.Total, maxTraceOperations)]
	for i := range out.Operations {
		o := &out.Operations[i]
		o.SharePct, o.BarPct = percentOf(o.TotalMs, total), percentOf(o.TotalMs, most)
	}
	return out
}

// servicesOfOperations 各服务有几个接口，一共占用时间多的在前
func servicesOfOperations(rows []model.TraceOperation) []model.TraceOperationService {
	type key struct{ namespace, name string }
	spent, count := map[key]float64{}, map[key]int{}
	keys := []key{}
	for _, o := range rows {
		k := key{o.Namespace, o.Service}
		if count[k] == 0 {
			keys = append(keys, k)
		}
		count[k]++
		spent[k] += o.TotalMs
	}
	slices.SortStableFunc(keys, func(a, b key) int { return cmp.Compare(spent[b], spent[a]) })
	out := []model.TraceOperationService{}
	for _, k := range keys {
		out = append(out, model.TraceOperationService{Name: k.name, Namespace: k.namespace, Operations: count[k]})
	}
	return out
}

// OperationSpread 一个接口的请求加起来的统计与耗时分布
type OperationSpread struct {
	Received, Failed int64
	estimated        float64
	latency          apm.LatencyCounts
}

// OperationSpreadOf 把各份（一段时间一份）加起来
func OperationSpreadOf(parts []apm.RequestStats) (*OperationSpread, error) {
	out := &OperationSpread{}
	for _, p := range parts {
		out.Received, out.Failed, out.estimated = out.Received+p.Count, out.Failed+p.Errors, out.estimated+p.Total()
		if err := out.latency.Add(p.Latency, p.MinNs, p.MaxNs); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SlowestFromMs 最慢的 n 个都不短于多少毫秒
func (s *OperationSpread) SlowestFromMs(n int) float64 { return s.latency.SlowestFromMs(uint64(n)) }

// OperationLatency 画成十几根柱子
func OperationLatency(s *OperationSpread, metered *apm.MeteredRequests) *model.OperationLatency {
	weight := apm.WeightOf(s.Received, s.estimated)
	out := &model.OperationLatency{Requests: apm.Estimated(s.Received, weight), MinMs: apm.RoundTo(s.latency.MinMs(), 2), MaxMs: apm.RoundTo(s.latency.MaxMs(), 2),
		Bars: []model.OperationBar{}, Sampling: model.SamplingOf(weight, metered)}
	bars, highest := s.latency.Bars(latencyBars, slowQuantile), uint64(1)
	for _, b := range bars {
		highest = max(highest, b.Count)
	}
	for _, b := range bars {
		out.Bars = append(out.Bars, model.OperationBar{FromMs: b.FromMs, ToMs: b.ToMs, Count: apm.Estimated(int64(b.Count), weight),
			HeightPct: percentOf(float64(b.Count), float64(highest)), Slow: b.Slow})
	}
	return out
}

// OperationRequests 一个个请求；标不标慢与柱子的黄色同一条线
func OperationRequests(rows []apm.OperationRequest, s *OperationSpread) []model.OperationRequest {
	slowFrom := math.Inf(1)
	for _, b := range s.latency.Bars(latencyBars, slowQuantile) {
		if b.Slow {
			slowFrom = b.FromMs
			break
		}
	}
	out := []model.OperationRequest{}
	for _, r := range rows {
		out = append(out, model.OperationRequest{TraceID: r.TraceID, Timestamp: r.Timestamp, DurationMs: r.DurationMs, Failed: r.Failed, Slow: r.DurationMs >= slowFrom, Status: r.Status})
	}
	return out
}

// percentOf part 占 whole 的百分之几，一位小数；whole 为 0 时为 0
func percentOf(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	return apm.RoundTo(part/whole*100, 1)
}

// errorPercent 出错的占比 → 百分数，两位小数；有但不到半个 0.01% 的留两位有效数字，不取整成 0（那样会说成一条都没错）
func errorPercent(ratio float64) float64 {
	pct := math.Round(ratio*10000) / 100
	if pct != 0 || ratio < 1e-12 { // 从成功率减出来的，留一点浮点误差
		return pct
	}
	scale := math.Pow(10, 1-math.Floor(math.Log10(ratio*100)))
	return math.Round(ratio*100*scale) / scale
}
