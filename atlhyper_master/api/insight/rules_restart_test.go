package insight

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

var testNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// restartedPod 累计重启 restarts 次、上一次结束在 at 的 Pod（at 为空 = 时刻不知道）
func restartedPod(name string, restarts int32, at string) cluster.Pod {
	p := nodePod(name, "100Mi", restarts)
	p.Containers = []cluster.PodContainerDetail{{Name: "app", RestartCount: restarts, LastTerminationTime: at}}
	return p
}

// 点名重启只算上一次重启在 24 小时内的（正好 24 小时算）；更早的不点名；时刻不知道的照旧算；没重启过的不算
func TestRecentRestartOf(t *testing.T) {
	cutoff := testNow.Add(-RecentTerminationWindow)
	cases := []struct {
		name   string
		pod    cluster.Pod
		recent bool
		at     string
	}{
		{"2 小时前", restartedPod("a", 3, "2026-12-09T10:00:00Z"), true, "2026-12-09T10:00:00Z"},
		{"正好 24 小时", restartedPod("a", 3, "2026-12-08T12:00:00Z"), true, "2026-12-08T12:00:00Z"},
		{"3 天前", restartedPod("a", 9, "2026-12-06T12:00:00Z"), false, ""},
		{"时刻不知道", restartedPod("a", 2, ""), true, ""},
		{"没重启过", restartedPod("a", 0, ""), false, ""},
	}
	for _, c := range cases {
		r, ok := recentRestartOf(&c.pod, cutoff)
		got := ""
		if !r.at.IsZero() {
			got = r.at.Format(time.RFC3339)
		}
		if ok != c.recent || got != c.at {
			t.Errorf("%s：recent=%v at=%q", c.name, ok, got)
		}
	}

	// 两个容器：一个很早以前重启过，一个 1 小时前 → 近期，时刻取 1 小时前
	two := restartedPod("b", 5, "2026-12-01T00:00:00Z")
	two.Containers = append(two.Containers, cluster.PodContainerDetail{Name: "sidecar", RestartCount: 1, LastTerminationTime: "2026-12-09T11:00:00Z"})
	if r, ok := recentRestartOf(&two, cutoff); !ok || r.at.Format(time.RFC3339) != "2026-12-09T11:00:00Z" || r.restarts != 5 {
		t.Errorf("两个容器取最近的：%+v %v", r, ok)
	}
	// 一个很早以前，另一个时刻不知道 → 不能排除，照旧算、不写时刻
	unknown := restartedPod("c", 4, "2026-12-01T00:00:00Z")
	unknown.Containers = append(unknown.Containers, cluster.PodContainerDetail{Name: "sidecar", RestartCount: 1})
	if r, ok := recentRestartOf(&unknown, cutoff); !ok || !r.at.IsZero() {
		t.Errorf("有容器时刻不知道：%+v %v", r, ok)
	}
}

// 节点结论：很早以前重启过的不点名、算进「近 24 小时没重启」；点名的写上一次重启的时刻与累计次数
func TestNodeInsight_RestartsByWindow(t *testing.T) {
	v := view("node-4", model.ToneOK, model.NodeStatusOK, 44)
	pods := []cluster.Pod{restartedPod("old-1", 27, "2026-12-01T00:00:00Z"), restartedPod("recent-1", 2, "2026-12-09T10:00:00Z"), nodePod("web-1", "80Mi", 0)}
	got := nodeInsight(&v, pods, &model.HardwareHealthResponse{}, testNow)
	if d := asJSON(t, got.Detail); d != `[{"code":"node.usage","params":{"cpuPct":0,"memoryPct":44}},{"code":"node.pod_restarted_at","params":{"at":"2026-12-09T10:00:00Z","pod":"recent-1","restarts":2}},{"code":"node.others_ok","params":{"count":2,"span":86400}},{"code":"node.hardware_ok","params":{}}]` {
		t.Errorf("detail %s", d)
	}

	// 都是很早以前重启的：一句也不说重启
	old := []cluster.Pod{restartedPod("old-1", 27, "2026-12-01T00:00:00Z"), nodePod("web-1", "80Mi", 0)}
	if d := asJSON(t, nodeInsight(&v, old, &model.HardwareHealthResponse{}, testNow).Detail); d != `[{"code":"node.usage","params":{"cpuPct":0,"memoryPct":44}},{"code":"node.hardware_ok","params":{}}]` {
		t.Errorf("都是早先重启的 %s", d)
	}
}

// 基础设施页：吃紧的节点上点名的是近期重启过的里累计最多的，写上一次重启的时刻
func TestInfraInsight_RestartsByWindow(t *testing.T) {
	pods := []cluster.Pod{restartedPod("old-1", 27, "2026-12-01T00:00:00Z"), restartedPod("recent-1", 2, "2026-12-09T10:00:00Z"), restartedPod("recent-2", 5, "2026-12-09T09:00:00Z")}
	top := mostRestartedRecently(pods, testNow.Add(-RecentTerminationWindow))
	if top == nil || top.name != "recent-2" {
		t.Fatalf("近期重启过的里累计最多的：%+v", top)
	}
	views := okViews()
	views[5] = view("node-06", model.ToneCrit, model.NodeStatusMemoryTight, 93.04)
	got := infraInsight(infraInput{summary: summary(6, 6), views: views, health: &model.HardwareHealthResponse{}, topRestart: top})
	if d := asJSON(t, got.Detail); d != `[{"code":"infra.node_memory","params":{"pct":93}},{"code":"infra.pod_restarted_at","params":{"at":"2026-12-09T09:00:00Z","pod":"recent-2","restarts":5}}]` {
		t.Errorf("detail %s", d)
	}
	if mostRestartedRecently(pods[:1], testNow.Add(-RecentTerminationWindow)) != nil {
		t.Error("只有很早以前重启过的：不点名")
	}
}
