package baseline

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
)

const quietService = "shop/service/checkout"

// logsRound 一轮 OTel：checkout 与 gateway 都有链路数据；errors 为这一轮 checkout 的错误日志条数（0 = 不在错误清单里）
func logsRound(errors int64, stale bool) *cluster.OTelSnapshot {
	list := []logmodel.ServiceErrorCount{}
	if errors > 0 {
		list = append(list, logmodel.ServiceErrorCount{Namespace: "shop", Service: "checkout", Count: errors})
	}
	otel := &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout", SpanCount: 100}, {Namespace: "shop", Name: "gateway", SpanCount: 100}},
		LogsSummary: &logmodel.Summary{SeverityCounts: map[string]int64{"ERROR": errors}, ServiceErrors: list},
	}
	if stale {
		otel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalLogs}}
	}
	return otel
}

// logErrorResult 这一轮 checkout 错误日志条数的判定（没有为 nil）
func logErrorResult(results []*aiops.AnomalyResult) *aiops.AnomalyResult {
	for _, r := range results {
		if r.EntityKey == quietService && r.MetricName == LogErrorMetric {
			return r
		}
	}
	return nil
}

// 平时零错误（有链路数据、不在错误清单里）的服务每轮补一个 0：连续 10 个 0 之后第一次大量报错立即判出异常
func TestLogZeroFill_QuietServiceBurstDetected(t *testing.T) {
	m := NewStateManager(nil)
	for range 12 {
		m.Update("c1", ExtractMetrics("c1", &cluster.ClusterSnapshot{}, logsRound(0, false)))
	}
	burst := logErrorResult(m.Update("c1", ExtractMetrics("c1", &cluster.ClusterSnapshot{}, logsRound(200, false))))
	t.Logf("突然 200 条错误日志：%+v", burst)
	if burst == nil || !burst.IsAnomaly {
		t.Fatal("平时零错误、突然大量报错应判出异常")
	}
}

// 对照：日志那一路这一轮沿用（Agent 标了）、旧版 Agent 没有按服务的清单、清单到了条数上限（可能截掉了）——都不补 0
func TestLogZeroFill_NotFilledWithoutFreshCompleteList(t *testing.T) {
	cases := map[string]func() *cluster.OTelSnapshot{
		"日志沿用": func() *cluster.OTelSnapshot { return logsRound(0, true) },
		"旧版Agent": func() *cluster.OTelSnapshot {
			o := logsRound(0, false)
			o.LogsSummary.ServiceErrors = nil
			return o
		},
		"清单到了上限": func() *cluster.OTelSnapshot {
			o := logsRound(0, false)
			for i := range logmodel.MaxServiceErrors {
				o.LogsSummary.ServiceErrors = append(o.LogsSummary.ServiceErrors, logmodel.ServiceErrorCount{Namespace: "other", Service: string(rune('a' + i%26)), Count: 5})
			}
			return o
		},
	}
	for name, round := range cases {
		t.Run(name, func(t *testing.T) {
			points := ExtractMetrics("c1", &cluster.ClusterSnapshot{}, round())
			for _, p := range points {
				if p.EntityKey == quietService && p.MetricName == LogErrorMetric {
					t.Fatalf("不应补 0：%+v", p)
				}
			}
		})
	}
}

// 对照：平时那几轮日志这一路是沿用的（不补 0），突然大量报错时还在冷启动，不判（与改之前一样）
func TestLogZeroFill_StaleQuietRoundsNotJudged(t *testing.T) {
	m := NewStateManager(nil)
	for range 12 {
		m.Update("c1", ExtractMetrics("c1", &cluster.ClusterSnapshot{}, logsRound(0, true)))
	}
	if burst := logErrorResult(m.Update("c1", ExtractMetrics("c1", &cluster.ClusterSnapshot{}, logsRound(200, false)))); burst != nil {
		t.Fatalf("平时没补 0，冷启动中不应判：%+v", burst)
	}
}
