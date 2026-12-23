package hourstats

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

// 一个大一点的集群存多大、合一次多久：每小时 200 个接口、每个 40 个请求，60 条服务之间的调用、120 组调用一侧。
// 7 天的合起来平时约 0.2 秒、压缩后约 5 MB；这里的上限放宽到 3 秒、20 MB
func TestSizeAndSpeed(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	stats := func(n int) apm.RequestStats {
		spans := make([]fakeSpan, n)
		for i := range spans {
			spans[i].durNs = uint64(20e6 * (0.2 + rng.ExpFloat64()))
		}
		return statsOf(spans)
	}
	var stored int
	var readTime time.Duration
	g := &gathered{}
	const hours = 48 // 按比例折成 7 天
	for h := range int64(hours) {
		p := apm.HourStats{Scheme: 1}
		for i := range 30 {
			p.Services = append(p.Services, apm.HourService{Hour: h * 3600, Name: fmt.Sprintf("service-%d", i), Namespace: "shop", RequestStats: stats(100)})
		}
		for i := range 200 {
			p.Operations = append(p.Operations, apm.HourOperation{Hour: h * 3600, Service: fmt.Sprintf("service-%d", i%30), Namespace: "shop", Operation: fmt.Sprintf("GET /orders/{id}/part-%d", i), RequestStats: stats(40)})
		}
		for i := range 60 {
			p.Edges = append(p.Edges, apm.HourEdge{Hour: h * 3600, Source: fmt.Sprintf("service-%d", i%30), SourceNamespace: "shop", Target: fmt.Sprintf("service-%d", (i+7)%30), TargetNamespace: "shop", RequestStats: stats(60)})
		}
		for i := range 120 {
			p.Clients = append(p.Clients, apm.HourClientCall{Hour: h * 3600, ClientCallKey: apm.ClientCallKey{Service: fmt.Sprintf("service-%d", i%30), Namespace: "shop", PeerHost: fmt.Sprintf("peer-%d", i)}, RequestStats: stats(60)})
		}
		b, err := pack(hourPayload{Traces: &p})
		if err != nil {
			t.Fatal(err)
		}
		stored += len(b)
		started := time.Now()
		back, err := unpack(b)
		if err != nil {
			t.Fatal(err)
		}
		readTime += time.Since(started)
		g.add(back)
	}
	w := span{time.Unix(0, 0), time.Unix(hours*3600, 0)}
	started := time.Now()
	for _, compose := range []func() error{
		func() error { _, err := servicesOf(g, w); return err },
		func() error { _, err := operationsOf(g, w); return err },
		func() error { _, err := topologyOf(g, w); return err },
	} {
		if err := compose(); err != nil {
			t.Fatal(err)
		}
	}
	composed := time.Since(started)
	week := 7 * 24 / float64(hours)
	size, took := float64(stored)*week, time.Duration(float64(readTime+composed)*week)
	t.Logf("7 天压缩后约 %.1f MB；读出并合出服务、接口、拓扑约 %v", size/1e6, took.Round(time.Millisecond))
	if size > 20e6 || took > 3*time.Second {
		t.Errorf("7 天存 %.0f 字节、用 %v", size, took)
	}
}
