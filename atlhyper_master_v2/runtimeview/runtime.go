// Package runtimeview 服务详情「运行时」页签的组装：Agent 按统一名查好、各 Pod 合计的运行时指标 →
// 页面要的形状（连接池的状态、从什么时候起占满、在上报的 Pod 数）。判断都在这里，前端只按代码出文字。
package runtimeview

import (
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// busyRatio 在用达到上限的这个比例算「接近上限」
const busyRatio = 0.8

func points(s *apm.RuntimeSeries) []model.RuntimePoint {
	out := []model.RuntimePoint{}
	if s == nil {
		return out
	}
	for _, p := range s.Points {
		out = append(out, model.RuntimePoint{At: p.At.UTC().Format(time.RFC3339), Value: p.Value})
	}
	return out
}

func last(s *apm.RuntimeSeries) *float64 {
	if s == nil || len(s.Points) == 0 {
		return nil
	}
	v := s.Points[len(s.Points)-1].Value
	return &v
}

// poolState 在用到上限且有排队 = 占满；在用到上限的 busyRatio = 接近上限；没报上限 = 判断不了
func poolState(used, max, pending float64, hasMax bool) string {
	switch {
	case !hasMax || max <= 0:
		return model.RuntimePoolUnknown
	case used >= max && pending > 0:
		return model.RuntimePoolSaturated
	case used >= busyRatio*max:
		return model.RuntimePoolBusy
	}
	return model.RuntimePoolOK
}

// Build 组装运行时页签。data 为 nil 或一个指标都没有时为「没接入」；totalPods 是这个服务的 Pod 数（快照里同名工作负载的）
func Build(data *apm.RuntimeData, totalPods int, from, to time.Time) *model.ServiceRuntime {
	out := &model.ServiceRuntime{
		From: from.UTC().Format(time.RFC3339), To: to.UTC().Format(time.RFC3339),
		Pods: model.RuntimePods{Total: totalPods}, Goroutines: []model.RuntimePoint{}, HeapBytes: []model.RuntimePoint{},
		Pools: []model.ServiceRuntimePool{}, Anomalies: []model.RuntimeAnomaly{}, Metrics: []string{},
	}
	if data == nil || (len(data.Series) == 0 && len(data.Quantiles) == 0) {
		out.Reason = model.RuntimeNoMetrics
		return out
	}
	out.Instrumented, out.Language, out.StepSeconds = true, data.Language, data.StepSeconds
	out.Pods.Reporting = len(data.Pods)

	type poolKey = string
	pools := map[poolKey]map[string]*apm.RuntimeSeries{}
	metrics := map[string]bool{}
	for i := range data.Series {
		s := &data.Series[i]
		metrics[s.Metric] = true
		switch s.Metric {
		case apm.RuntimeGoroutines:
			out.Goroutines = points(s)
		case apm.RuntimeHeapBytes:
			out.HeapBytes = points(s)
		case apm.RuntimePoolUsed, apm.RuntimePoolMax, apm.RuntimePoolPending, apm.RuntimePoolIdle:
			if pools[s.Pool] == nil {
				pools[s.Pool] = map[string]*apm.RuntimeSeries{}
			}
			pools[s.Pool][s.Metric] = s
		}
	}
	waits := map[string]float64{}
	for _, q := range data.Quantiles {
		metrics[q.Metric] = true
		switch q.Metric {
		case apm.RuntimeGCPause:
			v := q.P99
			out.GCPauseP99Ms = &v
		case apm.RuntimePoolWait:
			waits[q.Pool] = q.P95
			if pools[q.Pool] == nil {
				pools[q.Pool] = map[string]*apm.RuntimeSeries{}
			}
		}
	}
	for name, ser := range pools {
		p := model.ServiceRuntimePool{
			Name: name, Used: last(ser[apm.RuntimePoolUsed]), Max: last(ser[apm.RuntimePoolMax]), Pending: last(ser[apm.RuntimePoolPending]),
			UsedSeries: points(ser[apm.RuntimePoolUsed]), PendingSeries: points(ser[apm.RuntimePoolPending]),
		}
		if w, ok := waits[name]; ok {
			p.WaitP95Ms = &w
		}
		p.State = poolState(deref(p.Used), deref(p.Max), deref(p.Pending), p.Max != nil)
		if p.State == model.RuntimePoolSaturated {
			out.Anomalies = append(out.Anomalies, model.RuntimeAnomaly{Code: model.RuntimeAnomalyPoolSaturated, Pool: name, Since: saturatedSince(ser)})
		}
		out.Pools = append(out.Pools, p)
	}
	sort.Slice(out.Pools, func(i, j int) bool {
		// 占满的在前，其余按名字
		si, sj := out.Pools[i].State == model.RuntimePoolSaturated, out.Pools[j].State == model.RuntimePoolSaturated
		if si != sj {
			return si
		}
		return out.Pools[i].Name < out.Pools[j].Name
	})
	for m := range metrics {
		out.Metrics = append(out.Metrics, m)
	}
	sort.Strings(out.Metrics)
	return out
}

// saturatedSince 从最后一个点往前，连续「在用到上限且有排队」的第一个点
func saturatedSince(ser map[string]*apm.RuntimeSeries) string {
	used, max, pending := byTime(ser[apm.RuntimePoolUsed]), byTime(ser[apm.RuntimePoolMax]), byTime(ser[apm.RuntimePoolPending])
	times := make([]time.Time, 0, len(used))
	for at := range used {
		times = append(times, at)
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	since := ""
	for i := len(times) - 1; i >= 0; i-- {
		at := times[i]
		m, ok := max[at]
		if !ok || m <= 0 || used[at] < m || pending[at] <= 0 {
			break
		}
		since = at.UTC().Format(time.RFC3339)
	}
	return since
}

func byTime(s *apm.RuntimeSeries) map[time.Time]float64 {
	out := map[time.Time]float64{}
	if s != nil {
		for _, p := range s.Points {
			out[p.At.UTC()] = p.Value
		}
	}
	return out
}

func deref(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

// TotalPods 这个服务的 Pod 数：快照里同名的 Deployment / StatefulSet / DaemonSet 拥有的 Pod（与服务详情认工作负载的规则一致）
func TotalPods(snap *cluster.ClusterSnapshot, namespace, name string) int {
	if snap == nil {
		return 0
	}
	for _, kind := range []string{"Deployment", "StatefulSet", "DaemonSet"} {
		if pods, _ := snap.PodsOwnedBy(namespace, kind, name); len(pods) > 0 {
			return len(pods)
		}
	}
	return 0
}
