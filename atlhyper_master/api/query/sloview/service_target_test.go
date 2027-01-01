package sloview

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 一个服务的延迟目标：转到它的各个域名里最紧的 P95 目标（没配过的用默认 300 毫秒）；没有域名转到它时没有目标
func TestServiceLatencyTarget(t *testing.T) {
	routes := []cluster.HostRoute{
		{Host: "a.example.com", Backends: []string{"shop/api"}},
		{Host: "b.example.com", Backends: []string{"shop/api", "shop/web"}},
		{Host: "c.example.com", Backends: []string{"shop/web"}},
	}
	targets := []model.SLOTargetResponse{{Host: "a.example.com", P95LatencyTarget: 800}, {Host: "b.example.com", P95LatencyTarget: 200}}
	host, ms, ok := ServiceLatencyTarget(routes, targets, "shop/api")
	if !ok || host != "b.example.com" || ms != 200 {
		t.Errorf("取最紧的：%s %v %v", host, ms, ok)
	}
	if host, ms, ok := ServiceLatencyTarget(routes, targets, "shop/web"); !ok || ms != 200 || host != "b.example.com" {
		t.Errorf("c 没配过用默认 300，仍是 b 更紧：%s %v", host, ms)
	}
	if _, _, ok := ServiceLatencyTarget(routes, targets, "shop/worker"); ok {
		t.Error("没有域名转到它")
	}
}
