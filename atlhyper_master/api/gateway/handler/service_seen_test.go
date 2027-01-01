package handler

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 快照里见过的服务名：最近 15 分钟的服务清单、7 天里在链路里见过的（服务 → 工作负载、服务的环境）、接入体检查过的，任一处有就算
func TestServiceSeen_Sources(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	otel := &cluster.OTelSnapshot{
		APMServices:      []apm.APMService{{Name: "gateway", Namespace: "shop"}},
		ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "cart", Workload: "cart", LastSeen: at}},
		KnownServiceEnvs: []apm.KnownServiceEnv{{Namespace: "shop", Name: "payment", Environment: "prod", LastSeen: at}},
		Conformance:      &apm.ConformanceReport{Services: []apm.ServiceConformance{{Namespace: "shop", Name: "checkout"}}},
	}
	for name, want := range map[string]bool{"gateway": true, "cart": true, "payment": true, "checkout": true, "nope": false, "": false} {
		if got := ServiceSeen(otel, name); got != want {
			t.Errorf("%q：%v，want %v", name, got, want)
		}
	}
	if ServiceSeen(nil, "gateway") {
		t.Error("没有快照时谁都不算见过")
	}
}
