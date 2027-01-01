package baseline

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/slo"
)

func serviceRow(calls, failed int64) *cluster.OTelSnapshot {
	return &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "report", SpanCount: calls, ErrorCount: failed,
		SuccessRate: 1 - float64(failed)/float64(calls), P99Ms: 120, RPS: float64(calls) / 900}}}
}

// 错误率高要有至少 aiops.MinFailures 个失败：请求很少的服务失败一两个，比例就很高
func TestHighErrorRate_NeedsEnoughFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		otel *cluster.OTelSnapshot
		want bool
	}{
		{"五个里失败一个", serviceRow(5, 1), false},
		{"两个全失败", serviceRow(2, 2), false},
		{"三个全失败", serviceRow(3, 3), true},
		{"十个里失败三个", serviceRow(10, 3), true},
		{"旧版 Agent 不带次数：照旧只看比例", &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "report", SuccessRate: 0.5}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(findAllResults(ExtractOTelDeterministicAnomalies(tc.otel), "apm_high_error_rate")) > 0; got != tc.want {
				t.Errorf("算不算错误率高 = %v，要 %v", got, tc.want)
			}
		})
	}
}

// learned 平时学满（每 30 秒一轮），再来一轮 now，返回这一轮判成异常的指标
func learned(t *testing.T, usual func(i int) *cluster.OTelSnapshot, now *cluster.OTelSnapshot) map[string]bool {
	t.Helper()
	m, at := NewStateManager(nil), time.Unix(1700000000, 0)
	for i := range 2 * aiops.ColdStartMinCount {
		at = at.Add(30 * time.Second)
		m.UpdateAt("c1", ExtractMetrics("c1", &cluster.ClusterSnapshot{}, usual(i)), at)
	}
	got := map[string]bool{}
	for _, r := range m.UpdateAt("c1", ExtractMetrics("c1", &cluster.ClusterSnapshot{}, now), at.Add(30*time.Second)) {
		if r.IsAnomaly {
			got[r.EntityKey+" "+r.MetricName] = true
		}
	}
	return got
}

func ingressRow(calls, failed int64, avgMs float64) *cluster.OTelSnapshot {
	rate := 0.0
	if calls > 0 {
		rate = 100 * float64(failed) / float64(calls)
	}
	return &cluster.OTelSnapshot{SLOIngress: []slo.IngressSLO{{ServiceKey: "shop/cart", ErrorRate: rate, AvgMs: avgMs, TotalRequests: calls, TotalErrors: failed}}}
}

func errorLogs(n int64) *cluster.OTelSnapshot {
	sum := &logmodel.Summary{SeverityCounts: map[string]int64{"ERROR": n}, ServiceErrors: []logmodel.ServiceErrorCount{}}
	if n > 0 {
		sum.ServiceErrors = append(sum.ServiceErrors, logmodel.ServiceErrorCount{Namespace: "shop", Service: "report", Count: n})
	}
	return &cluster.OTelSnapshot{LogsSummary: sum}
}

// 和平时比的几项同样看个数：入口错误率、满 30 个请求的服务错误率、错误日志条数，个数太少时偏离再大也不算；
// 入口的平均耗时与服务的 P99 同一个门槛，请求太少时不判
func TestUsualComparison_NeedsEnoughOfThem(t *testing.T) {
	const ingressErrors, ingressSlow = "shop/ingress/cart error_rate", "shop/ingress/cart avg_latency"
	const serviceErrors, serviceLogs, allLogs = "shop/service/report apm_error_rate", "shop/service/report log_error_count", "_cluster/logs/global log_error_count"
	quietIngress := func(int) *cluster.OTelSnapshot { return ingressRow(12, 0, 80) }
	busyIngress := func(int) *cluster.OTelSnapshot { return ingressRow(300, 0, 80) }
	service := func(int) *cluster.OTelSnapshot { return serviceRow(40, 0) }
	oneLog := func(int) *cluster.OTelSnapshot { return errorLogs(1) }
	for _, tc := range []struct {
		name, metric string
		usual        func(i int) *cluster.OTelSnapshot
		now          *cluster.OTelSnapshot
		want         bool
	}{
		{"入口十二个请求失败一个", ingressErrors, quietIngress, ingressRow(12, 1, 80), false},
		{"入口十二个请求失败三个", ingressErrors, quietIngress, ingressRow(12, 3, 80), true},
		{"入口请求少，一个慢的拉高平均", ingressSlow, quietIngress, ingressRow(12, 0, 900), false},
		{"入口请求够数，平均变慢", ingressSlow, busyIngress, ingressRow(300, 0, 900), true},
		{"服务四十个请求失败两个", serviceErrors, service, serviceRow(40, 2), false},
		{"服务四十个请求失败三个，碰巧也会有", serviceErrors, service, serviceRow(40, 3), false},
		{"服务四十个请求失败四个", serviceErrors, service, serviceRow(40, 4), true},
		{"集群的错误日志从一条到两条", allLogs, oneLog, errorLogs(2), false},
		{"集群的错误日志从一条到三十条", allLogs, oneLog, errorLogs(30), true},
		{"服务的错误日志从没有到两条", serviceLogs, func(int) *cluster.OTelSnapshot { return withRow(errorLogs(0)) }, withRow(errorLogs(2)), false},
		{"服务的错误日志从没有到三十条", serviceLogs, func(int) *cluster.OTelSnapshot { return withRow(errorLogs(0)) }, withRow(errorLogs(30)), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := learned(t, tc.usual, tc.now); got[tc.metric] != tc.want {
				t.Errorf("%s 算不算异常 = %v，要 %v（%v）", tc.metric, got[tc.metric], tc.want, got)
			}
		})
	}
}

// withRow 带上服务的一行请求：没出错的服务补 0 条错误日志，要看这一轮有哪些服务
func withRow(otel *cluster.OTelSnapshot) *cluster.OTelSnapshot {
	otel.APMServices = serviceRow(40, 0).APMServices
	return otel
}

// 冷启动期触硬线要连着几个点：个数太少的点不算数，也把前面攒的作废
func TestColdStartBreach_TooFewDoesNotCount(t *testing.T) {
	m, at := NewStateManager(nil), time.Unix(1700000000, 0)
	play := func(failed int64, rounds int) (hit bool) {
		for range rounds {
			at = at.Add(30 * time.Second)
			for _, r := range m.UpdateAt("c1", extractAPMMetrics(serviceRow(40, failed)), at) {
				hit = hit || (r.IsAnomaly && r.MetricName == "apm_error_rate")
			}
		}
		return hit
	}
	if play(2, 10) { // 5%，正好触线，只有两个
		t.Error("四十个里失败两个：不算")
	}
	if play(4, 2) {
		t.Error("前面个数太少的几轮不能替这一段攒够时长")
	}
	if !play(4, 3) {
		t.Error("一直失败四个：满了防抖的时长要报")
	}
}

// 断得久了，断的那段学成了平时：修好之后错误率掉下来、耗时回到平时、错误日志少了，都不算异常；又坏了照样算
func TestUsualComparison_BackToNormalIsNotAnomaly(t *testing.T) {
	const errorRate, latency = "shop/ingress/cart error_rate", "shop/ingress/cart avg_latency"
	const serviceErrors, allLogs = "shop/service/report apm_error_rate", "_cluster/logs/global log_error_count"
	allFailing := func(i int) *cluster.OTelSnapshot { // 先好着（80 毫秒），后来全断（3 毫秒就回 503）
		if i < 100 {
			return ingressRow(300, 0, 80)
		}
		return ingressRow(300, 300, 3)
	}
	for _, tc := range []struct {
		name, metric string
		usual        func(i int) *cluster.OTelSnapshot
		now          *cluster.OTelSnapshot
		want         bool
	}{
		{"入口的错误率掉下来", errorRate, allFailing, ingressRow(300, 0, 80), false},
		{"入口的耗时回到平时", latency, allFailing, ingressRow(300, 0, 80), false},
		{"入口的耗时真的变慢了", latency, allFailing, ingressRow(300, 0, 900), true},
		{"服务的错误率掉下来", serviceErrors, func(int) *cluster.OTelSnapshot { return serviceRow(40, 30) }, serviceRow(40, 0), false},
		{"错误日志少了", allLogs, func(int) *cluster.OTelSnapshot { return errorLogs(400) }, errorLogs(20), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := learned(t, tc.usual, tc.now); got[tc.metric] != tc.want {
				t.Errorf("%s 判异常 = %v，应为 %v", tc.metric, got[tc.metric], tc.want)
			}
		})
	}
}
