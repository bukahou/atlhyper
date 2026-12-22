package serviceworkload

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 记下见过的服务环境：服务闲下来照样给；同一个落点只留最近一次的环境；7 天没见过的忘掉；每分钟曲线只补没有落点记录的服务
func TestRememberEnvs(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := newMemory(nil)
	enrich := func(at time.Time, otel *cluster.OTelSnapshot) []apm.KnownServiceEnv {
		m.now = func() time.Time { return at }
		snap := &cluster.ClusterSnapshot{OTel: otel}
		m.EnrichSnapshot("c1", snap)
		return snap.OTel.KnownServiceEnvs
	}
	got := enrich(t0, &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout", K8sNamespace: "shop"}},
		APMTimeSeries: []cluster.APMServiceTimeSeries{
			{Namespace: "ops", ServiceName: "batch", Environment: "prod", Points: []cluster.APMTimePoint{{Timestamp: t0.Add(-time.Minute)}}},
			{Namespace: "shop", ServiceName: "checkout", Environment: "", Points: []cluster.APMTimePoint{{Timestamp: t0}}},
		},
	})
	if len(got) != 2 || got[0].Name != "batch" || got[0].Environment != "prod" || got[1].Name != "checkout" || got[1].K8sNamespace != "shop" {
		t.Fatalf("第一轮：%+v", got)
	}
	// 应用开始报环境：同一个落点只留最近一次的；闲下来（不在服务清单里）照样给
	enrich(t0.Add(time.Minute), &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop"}}})
	got = enrich(t0.Add(2*time.Minute), &cluster.OTelSnapshot{})
	if len(got) != 2 || got[1].Environment != "dev" {
		t.Fatalf("同一个落点只留最近的环境、闲下来照样给：%+v", got)
	}
	// 7 天没见过的忘掉
	if got = enrich(t0.Add(apm.ServiceWorkloadWindow+time.Hour), &cluster.OTelSnapshot{}); len(got) != 0 {
		t.Fatalf("7 天没见过的忘掉：%+v", got)
	}
}
