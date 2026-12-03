package query

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

// 各服务最新值：按服务分开、各 Pod 合计、连接池按池分；同一个池的在用 / 上限 / 排队对到一起
func TestRuntimeNowFromSamples(t *testing.T) {
	at := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	pool := map[string]string{"db.client.connection.pool.name": "orders"}
	used := map[string]string{"db.client.connection.pool.name": "orders", "db.client.connection.state": "used"}
	samples := []serviceRuntimeSample{
		{service: "web", namespace: "shop", runtimeSample: runtimeSample{at: at, name: "go.goroutine.count", pod: "web-a", value: 40}},
		{service: "web", namespace: "shop", runtimeSample: runtimeSample{at: at, name: "go.goroutine.count", pod: "web-b", value: 60}},
		{service: "web", namespace: "shop", runtimeSample: runtimeSample{at: at, name: "go.memory.used", pod: "web-a", attrs: map[string]string{"go.memory.type": "other"}, value: 1000}},
		{service: "web", namespace: "shop", runtimeSample: runtimeSample{at: at, name: "db.client.connection.count", pod: "web-a", attrs: used, value: 10}},
		{service: "web", namespace: "shop", runtimeSample: runtimeSample{at: at, name: "db.client.connection.max", pod: "web-a", attrs: pool, value: 10}},
		{service: "web", namespace: "shop", runtimeSample: runtimeSample{at: at, name: "db.client.connection.pending_requests", pod: "web-a", attrs: pool, value: 3}},
		{service: "api", namespace: "shop", runtimeSample: runtimeSample{at: at, name: "jvm.thread.count", pod: "api-a", value: 20}},
	}
	got := runtimeNowFromSamples(samples)
	if len(got) != 2 || got[0].Service != "api" || got[1].Service != "web" {
		t.Fatalf("按服务分开、按名字排：%+v", got)
	}
	web := got[1]
	if web.Language != apm.RuntimeLangGo || web.Goroutines == nil || *web.Goroutines != 100 || web.HeapBytes == nil || *web.HeapBytes != 1000 {
		t.Errorf("各 Pod 合计：%+v", web)
	}
	if len(web.Pools) != 1 || web.Pools[0].Name != "orders" || !web.Pools[0].Saturated() {
		t.Errorf("同一个池对到一起、占满：%+v", web.Pools)
	}
	if api := got[0]; api.Language != apm.RuntimeLangJVM || api.HeapBytes != nil || len(api.Pools) != 0 {
		t.Errorf("没上报的项为 nil：%+v", api)
	}
}
