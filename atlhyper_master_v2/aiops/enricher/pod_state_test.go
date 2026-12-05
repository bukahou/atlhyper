package enricher

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
)

func podWith(ns, name string, containers ...cluster.PodContainerDetail) cluster.Pod {
	p := cluster.Pod{Containers: containers}
	p.Summary.Name, p.Summary.Namespace = name, ns
	return p
}

// A10：后台分析不能调工具，只看得到风险与时间线 → 只能写「原因未知」。
// 把快照里已有的容器状态（当前状态 / 重启次数 / 上次退出）带进上下文，零额外查询
func TestBuildPodStateContext(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		podWith("smoke", "crash-1", cluster.PodContainerDetail{
			Name: "app", State: "waiting", StateReason: "CrashLoopBackOff", RestartCount: 5,
			LastTerminationReason: "Error", LastTerminationMessage: "simulated failure: config missing",
			LastTerminationTime: "2026-10-12T13:05:54Z",
		}),
		podWith("other", "unrelated", cluster.PodContainerDetail{Name: "x", State: "running"}),
	}}
	entities := []*database.AIOpsIncidentEntity{
		{EntityKey: "smoke/pod/crash-1", Role: "root_cause"},
		{EntityKey: "smoke/service/web", Role: "affected"}, // 非 Pod 实体不处理
	}

	got := buildPodStateContext(snap, entities)
	for _, want := range []string{"smoke/pod/crash-1", "app", "CrashLoopBackOff", "重启 5 次", "上次退出: Error", "2026-10-12T13:05:54Z"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺少 %q：\n%s", want, got)
		}
	}
	if strings.Contains(got, "unrelated") {
		t.Errorf("不得带入与事件无关的 Pod：\n%s", got)
	}
}

func TestBuildPodStateContext_EmptyWhenNoPodOrNoSnapshot(t *testing.T) {
	entities := []*database.AIOpsIncidentEntity{{EntityKey: "smoke/pod/gone", Role: "root_cause"}}
	if got := buildPodStateContext(nil, entities); got != "" {
		t.Errorf("无快照应为空：%q", got)
	}
	if got := buildPodStateContext(&cluster.ClusterSnapshot{}, entities); got != "" {
		t.Errorf("快照里找不到 Pod 应为空：%q", got)
	}
}

// 容器终止信息里的文字是凭据档（容器可以把日志尾部写成终止信息）：不交给 AI；原因与时间照给（阳性对照）
func TestBuildPodStateContext_NoTerminationMessage(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		podWith("ns", "p", cluster.PodContainerDetail{Name: "c", LastTerminationReason: "Error", LastTerminationTime: "2026-12-06T01:02:03Z",
			LastTerminationMessage: "DB_PASSWORD=<REDACTED>-placeholder", StateMessage: "<REDACTED>-state-message"}),
	}}
	got := buildPodStateContext(snap, []*database.AIOpsIncidentEntity{{EntityKey: "ns/pod/p"}})
	if !strings.Contains(got, "上次退出: Error") || !strings.Contains(got, "2026-12-06T01:02:03Z") {
		t.Fatalf("阳性对照：原因与时间要在：\n%s", got)
	}
	if strings.Contains(got, "<REDACTED>") {
		t.Errorf("终止信息的文字不交给 AI：\n%s", got)
	}
}
