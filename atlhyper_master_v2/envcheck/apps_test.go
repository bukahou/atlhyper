package envcheck

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 应用发给本节点的 Agent 时，没有 Agent 在跑、上面又有应用的节点要点名；直接发给 Station 的不说
func TestStranded(t *testing.T) {
	agent := map[string]string{"app.kubernetes.io/component": "agent", "atlhyper.io/takes-applications": "true"}
	pod := func(name, namespace, node, phase string, labels map[string]string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: namespace, NodeName: node}, Status: cluster.PodStatus{Phase: phase, CPUUsage: "1m"}, Labels: labels}
	}
	world := func(policy string) Facts {
		f := installed("v1.35.0")
		service := &f.Snapshot.Services[0]
		service.Spec.InternalTrafficPolicy, service.Selector = policy, agent
		windows := node("win-1", "v1.35.0")
		windows.Info.OperatingSystem = "windows"
		f.Snapshot.Nodes = []cluster.Node{node("node-1", "v1.35.0"), node("node-2", "v1.35.0"), node("node-3", "v1.35.0"), node("node-4", "v1.35.0"), windows}
		stuck, old := maps.Clone(agent), map[string]string{"app.kubernetes.io/component": "agent"}
		f.Snapshot.Pods = []cluster.Pod{
			pod("web-1", "shop", "node-1", "Running", nil), pod("agent-1", "atlhyper", "node-1", "Running", agent),
			pod("web-2", "shop", "node-2", "Running", nil), pod("agent-2", "atlhyper", "node-2", "Pending", stuck),
			pod("dns", "kube-system", "node-3", "Running", nil), pod("done", "shop", "node-3", "Succeeded", nil), // 上面没有应用在跑
			pod("web-4", "shop", "node-4", "Running", nil), pod("agent-4", "atlhyper", "node-4", "Running", old), pod("fake", "shop", "node-4", "Running", agent),
			pod("iis", "shop", "win-1", "Running", nil),
		}
		return f
	}
	find := func(f Facts) *model.EnvironmentItem {
		check := Judge(f)
		if i := slices.IndexFunc(check.Attention, func(it model.EnvironmentItem) bool { return it.Key == model.EnvironmentAppsStranded }); i >= 0 {
			return &check.Attention[i]
		}
		return nil
	}
	if it := find(world("Local")); it == nil || fmt.Sprint(it.About["nodes"], it.About["count"]) != "[node-2 node-4 win-1] 3" || it.Why.Code != model.EnvAppsStrandedWhy {
		t.Errorf("得到 %+v", it)
	}
	if it := find(world("Cluster")); it != nil {
		t.Errorf("直接发给 Station 的：%+v", it)
	}
	if it := find(installed("v1.35.0")); it != nil {
		t.Errorf("没有写的：%+v", it)
	}
}
