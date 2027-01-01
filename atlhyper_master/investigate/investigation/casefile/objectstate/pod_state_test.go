package objectstate

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

// A10：后台分析不能调工具，只看得到风险与时间线 → 只能写「原因未知」。
// 把快照里已有的容器状态（当前状态 / 重启次数 / 上次退出）带进上下文，零额外查询
func TestBuildPodStateContext(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		casefiletest.PodWith("smoke", "crash-1", cluster.PodContainerDetail{
			Name: "app", State: "waiting", StateReason: "CrashLoopBackOff", RestartCount: 5,
			LastTerminationReason: "Error",
			LastTerminationTime:   "2026-10-12T13:05:54Z",
		}),
		casefiletest.PodWith("other", "unrelated", cluster.PodContainerDetail{Name: "x", State: "running"}),
	}}
	entities := []*database.AIOpsIncidentEntity{
		{EntityKey: "smoke/pod/crash-1", Role: "root_cause"},
		{EntityKey: "smoke/service/web", Role: "affected"}, // 非 Pod 实体不处理
	}

	got := BuildPodStateContext(snap, entities, incidentRound{})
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
	if got := BuildPodStateContext(nil, entities, incidentRound{}); got != "" {
		t.Errorf("无快照应为空：%q", got)
	}
	if got := BuildPodStateContext(&cluster.ClusterSnapshot{}, entities, incidentRound{}); got != "" {
		t.Errorf("快照里找不到 Pod 应为空：%q", got)
	}
}

// 被结束后又重启过的容器：列出来，提示可以读它上一次运行的日志（原因与时刻在容器状态一节里，这里不重复）；
// 没重启过、没被结束过的不列；没有快照为空
func TestBuildPreviousRunHint(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		casefiletest.PodWith("shop", "web-1",
			cluster.PodContainerDetail{Name: "app", State: "running", RestartCount: 3, LastTerminationReason: "OOMKilled", LastTerminationTime: "2026-12-08T09:00:00Z"},
			cluster.PodContainerDetail{Name: "sidecar", State: "running"},
			cluster.PodContainerDetail{Name: "fresh", State: "running", RestartCount: 1}),
		casefiletest.PodWith("shop", "web-2", cluster.PodContainerDetail{Name: "app", State: "running", RestartCount: 2, LastTerminationReason: "Error"}),
	}}
	entities := []*database.AIOpsIncidentEntity{{EntityKey: "shop/pod/web-1"}, {EntityKey: "shop/service/web"}}
	got := BuildPreviousRunHint(snap, entities)
	if !strings.Contains(got, "Pod shop/web-1 的容器 app") {
		t.Errorf("要列出被结束后重启的容器：\n%s", got)
	}
	for _, bad := range []string{"sidecar", "fresh", "web-2", "OOMKilled"} {
		if strings.Contains(got, bad) {
			t.Errorf("不该有 %q：\n%s", bad, got)
		}
	}
	if BuildPreviousRunHint(nil, entities) != "" || BuildPreviousRunHint(&cluster.ClusterSnapshot{Pods: []cluster.Pod{casefiletest.PodWith("shop", "web-1", cluster.PodContainerDetail{Name: "app"})}}, entities) != "" {
		t.Error("没有快照、没有被结束过的容器时为空")
	}
}

// 上一次退出早于这次事件开始（超过刚崩溃的那段时间）：写明不是这次的原因，免得把留在状态里的旧原因当成这次的；
// 阳性对照：事件开始前几分钟内退出的照常写、不加这句
func TestBuildPodStateContext_EarlierTerminationMarked(t *testing.T) {
	started := time.Date(2026, 12, 8, 5, 57, 53, 0, time.UTC)
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		casefiletest.PodWith("ns", "old", cluster.PodContainerDetail{Name: "c", State: "terminated", StateReason: "Error", RestartCount: 1,
			LastTerminationReason: "OOMKilled", LastTerminationTime: started.Add(-3*time.Hour - 34*time.Minute).Format(time.RFC3339)}),
		casefiletest.PodWith("ns", "fresh", cluster.PodContainerDetail{Name: "c", State: "running", RestartCount: 1,
			LastTerminationReason: "OOMKilled", LastTerminationTime: started.Add(-2 * time.Minute).Format(time.RFC3339)}),
	}}
	got := BuildPodStateContext(snap, []*database.AIOpsIncidentEntity{{EntityKey: "ns/pod/old"}, {EntityKey: "ns/pod/fresh"}}, incidentRound{Start: started})
	lines := strings.Split(got, "\n")
	var oldLine, freshLine string
	for i, l := range lines {
		if l == "ns/pod/old:" && i+1 < len(lines) {
			oldLine = lines[i+1]
		}
		if l == "ns/pod/fresh:" && i+1 < len(lines) {
			freshLine = lines[i+1]
		}
	}
	if !strings.Contains(oldLine, "上次退出: OOMKilled") || !strings.Contains(oldLine, "早于这次事件") {
		t.Errorf("早于事件的要写明：%q", oldLine)
	}
	if !strings.Contains(freshLine, "上次退出: OOMKilled") || strings.Contains(freshLine, "早于这次事件") {
		t.Errorf("事件前刚退出的照常写：%q", freshLine)
	}
}

// 正在被删除的 Pod：容器状态一节写明（发起删除的时刻与宽限），不让模型把强制结束当成别的原因
func TestBuildPodStateContext_PodBeingDeleted(t *testing.T) {
	deadline := time.Date(2026, 12, 9, 6, 7, 53, 0, time.UTC)
	grace := int64(600)
	pod := casefiletest.PodWith("data", "db-0", cluster.PodContainerDetail{Name: "db", State: "terminated", StateReason: "Error"})
	pod.Summary.DeletionTimestamp, pod.Summary.DeletionGracePeriodSeconds = &deadline, &grace
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{pod, casefiletest.PodWith("data", "db-1", cluster.PodContainerDetail{Name: "db", State: "running"})}}
	got := BuildPodStateContext(snap, []*database.AIOpsIncidentEntity{{EntityKey: "data/pod/db-0"}, {EntityKey: "data/pod/db-1"}}, incidentRound{})
	if !strings.Contains(got, "Pod 正在被删除（自 2026-12-09T05:57:53Z 起，宽限 600 秒") {
		t.Errorf("缺少正在被删除：\n%s", got)
	}
	if strings.Count(got, "正在被删除") != 1 {
		t.Errorf("只有正在删除的那个 Pod 写：\n%s", got)
	}
}

// 重启 0 次、没有上一次结束的记录：只说这个 Pod 实例上没有（⛔ 不写成没有被结束过），并给 Pod 的创建时刻；
// 创建晚于事件开始时写明是在那之后创建的（可能被删掉重建过），之前实例的结束记录看不到。
// 阳性对照：创建早于事件开始的只写创建时刻；容器有结束记录的 Pod 不加这一行
func TestBuildPodStateContext_NoTerminationRecord(t *testing.T) {
	started := time.Date(2026, 12, 8, 2, 20, 0, 0, time.UTC)
	rebuilt := casefiletest.PodWith("db", "store-1", cluster.PodContainerDetail{Name: "store", State: "running"})
	rebuilt.Summary.CreatedAt = started.Add(3*time.Hour + 37*time.Minute)
	steady := casefiletest.PodWith("db", "store-2", cluster.PodContainerDetail{Name: "store", State: "running"})
	steady.Summary.CreatedAt = started.Add(-48 * time.Hour)
	killed := casefiletest.PodWith("db", "store-3", cluster.PodContainerDetail{Name: "store", State: "running", RestartCount: 1,
		LastTerminationReason: "OOMKilled", LastTerminationTime: started.Add(time.Minute).Format(time.RFC3339)})
	killed.Summary.CreatedAt = started.Add(-48 * time.Hour)
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{rebuilt, steady, killed}}
	got := BuildPodStateContext(snap, []*database.AIOpsIncidentEntity{{EntityKey: "db/pod/store-1"}, {EntityKey: "db/pod/store-2"}, {EntityKey: "db/pod/store-3"}}, incidentRound{Start: started})

	sections := map[string]string{}
	for _, part := range strings.Split(got, "db/pod/")[1:] {
		name, body, _ := strings.Cut(part, ":\n")
		sections[name] = body
	}
	r := sections["store-1"]
	for _, want := range []string{"重启 0 次", "没有上一次结束的记录（只说明这个 Pod 实例上没有", "Pod 创建于 2026-12-08T05:57:00Z", "晚于这次事件开始", "可能被删掉重建过", "之前实例的结束记录在这里看不到"} {
		if !strings.Contains(r, want) {
			t.Errorf("重建过的 Pod 缺 %q：\n%s", want, r)
		}
	}
	s := sections["store-2"]
	if !strings.Contains(s, "没有上一次结束的记录") || !strings.Contains(s, "Pod 创建于 2026-12-06T02:20:00Z") || strings.Contains(s, "重建") {
		t.Errorf("创建早于事件开始的只写创建时刻：\n%s", s)
	}
	k := sections["store-3"]
	if !strings.Contains(k, "上次退出: OOMKilled") || strings.Contains(k, "Pod 创建于") || strings.Contains(k, "没有上一次结束的记录") {
		t.Errorf("有结束记录的照常写、不加创建时刻：\n%s", k)
	}
	if strings.Contains(got, "没有被结束过") {
		t.Errorf("不得写成没有被结束过：\n%s", got)
	}
}

// 功能三③：Pod → ReplicaSet → Deployment；解析不到就说未知，不靠去 hash 猜名
func TestPodOwner_Resolution(t *testing.T) {
	rs := cluster.ReplicaSet{CommonMeta: kube.CommonMeta{Name: "web-7d9f", Namespace: "ns", OwnerKind: "Deployment", OwnerName: "web"}}
	pod := func(name, ownerKind, ownerName string) cluster.Pod {
		p := casefiletest.PodWith("ns", name, cluster.PodContainerDetail{Name: "app", State: "running"})
		p.Summary.OwnerKind, p.Summary.OwnerName = ownerKind, ownerName
		return p
	}
	snap := &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{rs},
		Pods: []cluster.Pod{
			pod("web-7d9f-a", "ReplicaSet", "web-7d9f"),
			pod("api-5c4b-b", "ReplicaSet", "api-5c4b"), // RS 不在快照
			pod("db-0", "StatefulSet", "db"),
			pod("store-0", "StoreCluster", "store-0"), // 自定义资源
		},
	}
	entities := []*database.AIOpsIncidentEntity{
		{EntityKey: "ns/pod/web-7d9f-a"}, {EntityKey: "ns/pod/api-5c4b-b"}, {EntityKey: "ns/pod/db-0"}, {EntityKey: "ns/pod/store-0"},
	}
	got := BuildPodStateContext(snap, entities, incidentRound{})
	for _, want := range []string{
		"所属: Deployment ns/web（经 ReplicaSet web-7d9f）",
		"所属: ReplicaSet api-5c4b（上级未知）",
		"所属: StatefulSet ns/db",
		"所属: StoreCluster ns/store-0（自定义资源：AtlHyper 不记录它的变更，查对象的工具也读不了它；查变更与对象时按 Pod 查）",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
	if strings.Contains(got, "Deployment ns/api") {
		t.Errorf("不得猜 Deployment 名：\n%s", got)
	}
}
