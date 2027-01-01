package core

import (
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// easing.go 坏的停了以后，按窗口统计的几项（服务最近 15 分钟，入口与日志最近 5 分钟）还要过一阵才回得来。
// 这一阵里没有新的坏的进来，不算新证据：不开、不升级（不告诉人），已经开着的照旧走恢复；又坏了接着算

const (
	ingressErrorMetric   = "error_rate"
	ingressLatencyMetric = "avg_latency"
	logSpikeMetric       = aiops.MetricLogErrorSpike
)

// windowAmounts 各集群入口的失败数与耗时合计、错误日志条数（都是最近 5 分钟的），最近十分钟的各份
type windowAmounts struct {
	mu       sync.Mutex
	clusters map[string]map[string]*sustained.Amounts // 集群 → 实体键|指标
}

func amountKey(entityKey, metric string) string {
	if metric == logSpikeMetric {
		metric = baseline.LogErrorMetric
	}
	return entityKey + "|" + metric
}

// observe 收下一份；没采到、沿用上一份的那一路不收，以前记的留着
func (w *windowAmounts) observe(clusterID string, otel *cluster.OTelSnapshot, at time.Time) {
	if otel == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.clusters == nil {
		w.clusters = map[string]map[string]*sustained.Amounts{}
	}
	before, next := w.clusters[clusterID], map[string]*sustained.Amounts{}
	push := func(entityKey, metric string, n float64) {
		key := amountKey(entityKey, metric)
		if next[key] = before[key]; next[key] == nil {
			next[key] = &sustained.Amounts{}
		}
		next[key].Push(at, n)
	}
	keep := func(ofRoute func(metric string) bool) {
		for key, amounts := range before {
			if metric := key[strings.LastIndex(key, "|")+1:]; ofRoute(metric) {
				next[key] = amounts
			}
		}
	}
	isLog := func(metric string) bool { return metric == baseline.LogErrorMetric }
	if staleSignal(otel, cluster.OTelSignalIngressSLO) {
		keep(func(metric string) bool { return !isLog(metric) })
	} else {
		for _, ing := range otel.SLOIngress {
			key := aiops.IngressEntityKey(ing.ServiceKey)
			push(key, ingressErrorMetric, float64(ing.TotalErrors))
			push(key, ingressLatencyMetric, ing.AvgMs*float64(ing.TotalRequests))
		}
	}
	if otel.LogsSummary == nil || staleSignal(otel, cluster.OTelSignalLogs) {
		keep(isLog)
	} else {
		push(aiops.EntityKey("_cluster", "logs", "global"), baseline.LogErrorMetric, float64(otel.LogsSummary.SeverityCounts["ERROR"]))
		names := aiops.ServiceKeyIndexOf(otel)
		for _, e := range otel.LogsSummary.ServiceErrors {
			push(names.ResolveReported(e.Namespace, e.Service, e.Environment).Key(), baseline.LogErrorMetric, float64(e.Count))
		}
	}
	w.clusters[clusterID] = next
}

func (w *windowAmounts) easing(clusterID, entityKey, metric string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	a := w.clusters[clusterID][amountKey(entityKey, metric)]
	return a != nil && a.Easing()
}

// easingAnomalies 这一轮的异常里哪几条在好转；一条都没有时为 nil
func (e *engine) easingAnomalies(clusterID string, anomalies []*aiops.AnomalyResult) map[*aiops.AnomalyResult]bool {
	var out map[*aiops.AnomalyResult]bool
	for _, a := range anomalies {
		if !a.IsAnomaly {
			continue
		}
		var eased bool
		switch {
		case aiops.IsServiceErrorMetric(a.MetricName), aiops.IsServiceLatencyMetric(a.MetricName):
			eased = e.sustained.Easing(clusterID, a.ReadingKey(), a.MetricName)
		case a.MetricName == ingressErrorMetric, a.MetricName == ingressLatencyMetric, a.MetricName == baseline.LogErrorMetric, a.MetricName == logSpikeMetric:
			eased = e.amounts.easing(clusterID, a.ReadingKey(), a.MetricName)
		}
		if eased {
			if out == nil {
				out = map[*aiops.AnomalyResult]bool{}
			}
			out[a] = true
		}
	}
	return out
}
