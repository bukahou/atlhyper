// compose_services.go 由各小时合出服务列表、接口统计与各服务的曲线。
// 数的算法与 Agent 现查时一致：成功率、平均、每秒次数、舍入都同一套；分位数从相加后的耗时分布里读。

package hourstats

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// totals 一组请求加起来的统计
type totals struct {
	count, errors int64
	estimated     float64 // 按采样的比例估计一共几个；没有采样时与 count 一样
	sumNs         uint64
	latency       apm.LatencyCounts
}

func (t *totals) add(s apm.RequestStats) error {
	t.count += s.Count
	t.estimated += s.Total()
	t.errors += s.Errors
	t.sumNs += s.SumNs
	return t.latency.Add(s.Latency, s.MinNs, s.MaxNs)
}

func (t *totals) successRate() float64 { return 1 - float64(t.errors)/float64(t.count) }
func (t *totals) weight() float64      { return apm.WeightOf(t.count, t.estimated) }
func (t *totals) avgMs() float64       { return float64(t.sumNs) / float64(t.count) / 1e6 }

// pctMs 分位数（毫秒，两位小数，与 Agent 现查时同样的舍入）
func (t *totals) pctMs(q float64) float64 { return apm.RoundTo(t.latency.QuantileMs(q), 2) }

// grouped 按 K 分组加起来，记着各组
type grouped[K comparable] map[K]*totals

func (g grouped[K]) add(key K, s apm.RequestStats) error {
	t := g[key]
	if t == nil {
		t = &totals{}
		g[key] = t
	}
	return t.add(s)
}

func compareRefs(a, b apm.ServiceRef) int {
	return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Environment, b.Environment))
}

func refOf(s *apm.HourService) apm.ServiceRef {
	return apm.ServiceRef{Namespace: s.Namespace, Name: s.Name, Environment: s.Environment}
}

// eachService 过一遍各小时的服务行
func (g *gathered) eachService(visit func(*apm.HourService) error) error {
	for _, h := range g.traces {
		for i := range h.Services {
			if err := visit(&h.Services[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// servicesOf 服务列表：一行 =（服务名，命名空间，环境）
func servicesOf(g *gathered, w span) ([]apm.APMService, error) {
	sums := grouped[apm.ServiceRef]{}
	rows := map[apm.ServiceRef]*apm.APMService{}
	err := g.eachService(func(s *apm.HourService) error {
		ref := refOf(s)
		row := rows[ref]
		if row == nil {
			row = &apm.APMService{Name: ref.Name, Namespace: ref.Namespace, Environment: ref.Environment}
			rows[ref] = row
		}
		// K8s 落点取最新的那一小时的；那一小时没带的（空串）留着更早的
		newer := s.LatestNs > row.LatestSpanUnixNano
		place := func(to *string, v string) {
			if v != "" && (newer || *to == "") {
				*to = v
			}
		}
		place(&row.Workload, s.Workload)
		place(&row.K8sNamespace, s.K8sNamespace)
		place(&row.Pod, s.Pod)
		if s.WorkloadRef != "" && (newer || row.WorkloadName == "") {
			row.WorkloadKind, row.WorkloadName = apm.SplitWorkloadRef(s.WorkloadRef)
		}
		row.LatestSpanUnixNano = max(row.LatestSpanUnixNano, s.LatestNs)
		row.LatestSlowUnixNano = max(row.LatestSlowUnixNano, s.LatestSlowNs)
		return sums.add(ref, s.RequestStats)
	})
	if err != nil {
		return nil, err
	}
	out := make([]apm.APMService, 0, len(rows))
	for ref, row := range rows {
		t := sums[ref]
		row.SpanCount, row.ErrorCount = t.count, t.errors
		row.SuccessRate, row.AvgDurationMs = apm.RoundTo(t.successRate(), 4), apm.RoundTo(t.avgMs(), 2)
		row.P50Ms, row.P95Ms, row.P99Ms = t.pctMs(0.5), t.pctMs(0.95), t.pctMs(0.99)
		row.RPS, row.Weight = apm.RoundRPS(t.estimated/float64(w.seconds())), t.weight()
		out = append(out, *row)
	}
	slices.SortFunc(out, func(a, b apm.APMService) int { return compareRefs(a.Ref(), b.Ref()) })
	apm.DropForwardedPlaces(out)
	return out, nil
}

// operationsOf 各服务的接口统计，按请求数从多到少
func operationsOf(g *gathered, w span) ([]apm.OperationStats, error) {
	type key struct {
		apm.ServiceRef
		operation string
	}
	sums := grouped[key]{}
	for _, h := range g.traces {
		for i := range h.Operations {
			o := &h.Operations[i]
			if err := sums.add(key{apm.ServiceRef{Namespace: o.Namespace, Name: o.Service, Environment: o.Environment}, o.Operation}, o.RequestStats); err != nil {
				return nil, err
			}
		}
	}
	out := make([]apm.OperationStats, 0, len(sums))
	for k, t := range sums {
		out = append(out, apm.OperationStats{
			ServiceName: k.Name, Namespace: k.Namespace, Environment: k.Environment, OperationName: k.operation,
			SpanCount: t.count, ErrorCount: t.errors, SuccessRate: apm.RoundTo(t.successRate(), 4), AvgDurationMs: apm.RoundTo(t.avgMs(), 2),
			P50Ms: t.pctMs(0.5), P95Ms: t.pctMs(0.95), P99Ms: t.pctMs(0.99), RPS: apm.RoundRPS(t.estimated / float64(w.seconds())), Weight: t.weight(),
		})
	}
	slices.SortFunc(out, func(a, b apm.OperationStats) int {
		return cmp.Or(cmp.Compare(b.SpanCount, a.SpanCount), strings.Compare(a.ServiceName, b.ServiceName), strings.Compare(a.Namespace, b.Namespace),
			strings.Compare(a.Environment, b.Environment), strings.Compare(a.OperationName, b.OperationName))
	})
	return out[:min(len(out), apm.MaxListOperations)], nil
}

// operationLatencyOf 一个接口各小时的统计，原样给（各份可以相加，由要的人合）
func operationLatencyOf(g *gathered, p command.QueryTracesParams) []apm.RequestStats {
	out, scope := []apm.RequestStats{}, p.Scope()
	for _, h := range g.traces {
		for i := range h.Operations {
			if o := &h.Operations[i]; o.Service == p.Service && o.Operation == p.Operation && scope.Matches(o.Namespace, o.Environment) {
				out = append(out, o.RequestStats)
			}
		}
	}
	return out
}

// bucketOf 一个整点落在哪一格（格从纪元算起，与 Agent 现查时的切法相同）
func bucketOf(hour, step int64) int64 { return hour - hour%step }

// servicesSeriesOf 各服务的曲线（服务列表的迷你曲线：请求数、成功率、P95）；点数到了上限时去掉最后一个（可能不全的）服务并标 Truncated
func servicesSeriesOf(g *gathered, w span, step int64) (*apm.ServicesTimeSeries, error) {
	type key struct {
		apm.ServiceRef
		bucket int64
	}
	sums := grouped[key]{}
	if err := g.eachService(func(s *apm.HourService) error {
		return sums.add(key{refOf(s), bucketOf(s.Hour, step)}, s.RequestStats)
	}); err != nil {
		return nil, err
	}
	keys := make([]key, 0, len(sums))
	for k := range sums {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b key) int {
		return cmp.Or(compareRefs(a.ServiceRef, b.ServiceRef), cmp.Compare(a.bucket, b.bucket))
	})
	out := &apm.ServicesTimeSeries{StepSeconds: step, Services: []apm.ServiceTimeSeries{}}
	for i, k := range keys {
		if i == apm.MaxServicesSeriesRows {
			out.Truncated = true
			out.Services = out.Services[:len(out.Services)-1]
			break
		}
		if i == 0 || keys[i-1].ServiceRef != k.ServiceRef {
			out.Services = append(out.Services, apm.ServiceTimeSeries{Service: k.Name, Namespace: k.Namespace, Environment: k.Environment, StepSeconds: step, Points: []apm.TimePoint{}})
		}
		t := sums[k]
		last := &out.Services[len(out.Services)-1]
		last.Points = append(last.Points, apm.TimePoint{Timestamp: time.Unix(k.bucket, 0).UTC(), RPS: rpsIn(t.estimated, k.bucket, step, w), Weight: t.weight(),
			SuccessRate: apm.RoundTo(t.successRate(), 4), P95Ms: t.pctMs(0.95)})
	}
	return out, nil
}

func rpsIn(requests float64, bucket, step int64, w span) float64 {
	return apm.RoundRPS(requests / apm.BucketSeconds(time.Unix(bucket, 0), step, w.from, w.to))
}

// serviceSeriesOf 一个服务的曲线；scope 不分命名空间、不分环境时合在一起
func serviceSeriesOf(g *gathered, w span, step int64, service string, scope apm.ServiceScope) (*apm.ServiceTimeSeries, error) {
	sums := grouped[int64]{}
	if err := g.eachService(func(s *apm.HourService) error {
		if s.Name != service || (scope.Namespace != "" && s.Namespace != scope.Namespace) || (scope.Env != nil && s.Environment != *scope.Env) {
			return nil
		}
		return sums.add(bucketOf(s.Hour, step), s.RequestStats)
	}); err != nil {
		return nil, err
	}
	out := &apm.ServiceTimeSeries{Service: service, Namespace: scope.Namespace, StepSeconds: step, Points: []apm.TimePoint{}}
	if scope.Env != nil {
		out.Environment = *scope.Env
	}
	buckets := make([]int64, 0, len(sums))
	for b := range sums {
		buckets = append(buckets, b)
	}
	slices.Sort(buckets)
	for _, b := range buckets[max(0, len(buckets)-command.MaxHistoryBuckets):] { // 到了上限时留最新的
		t := sums[b]
		out.Points = append(out.Points, apm.TimePoint{Timestamp: time.Unix(b, 0).UTC(), RPS: rpsIn(t.estimated, b, step, w), Weight: t.weight(), SuccessRate: apm.RoundTo(t.successRate(), 4),
			AvgMs: apm.RoundTo(t.avgMs(), 2), P50Ms: t.pctMs(0.5), P95Ms: t.pctMs(0.95), P99Ms: t.pctMs(0.99), ErrorCount: apm.Estimated(t.errors, t.weight())})
	}
	return out, nil
}
