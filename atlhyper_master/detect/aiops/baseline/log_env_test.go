package baseline

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/log"
)

// 同名服务两个环境：日志带了环境时错误数各落在各自环境的服务实体上（以前两行都认不准环境、落在不带环境的键上）；
// 日志没报环境（应用没报、或旧版 Agent）时与以前一样按这一轮的服务清单认
func TestExtractLogMetrics_ServiceErrorsByEnvironment(t *testing.T) {
	otel := &cluster.OTelSnapshot{
		APMServices: []apm.APMService{
			{Name: "checkout", Namespace: "shop", Environment: "prod", SuccessRate: 1},
			{Name: "checkout", Namespace: "shop", Environment: "dev", SuccessRate: 1},
			{Name: "cart", Namespace: "shop", Environment: "prod", SuccessRate: 1},
		},
		LogsSummary: &log.Summary{ServiceErrors: []log.ServiceErrorCount{
			{Namespace: "shop", Service: "checkout", Environment: "prod", Count: 9},
			{Namespace: "shop", Service: "checkout", Environment: "dev", Count: 2},
			{Namespace: "shop", Service: "cart", Count: 4}, // 日志没报环境：按服务清单认（只有 prod）
		}},
	}
	got := serviceLogErrorCounts(t, extractLogMetrics(otel))
	want := map[string]float64{
		aiops.ServiceKey("shop", "checkout", "prod"): 9,
		aiops.ServiceKey("shop", "checkout", "dev"):  2,
		aiops.ServiceKey("shop", "cart", "prod"):     4,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s：%v，期望 %v（全部：%v）", k, got[k], v, got)
		}
	}
	if _, ok := got[aiops.ServiceKey("shop", "checkout", "")]; ok {
		t.Errorf("报了环境的不再落到不带环境的键上：%v", got)
	}
}
