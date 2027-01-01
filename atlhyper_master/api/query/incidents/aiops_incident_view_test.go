package incidents

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

func crashPod(name string, restarts int32) cluster.Pod {
	pod := cluster.Pod{}
	pod.Summary.Name, pod.Summary.Namespace = name, "shop"
	pod.Status.Phase, pod.Status.Ready, pod.Status.Restarts = "Running", "0/1", restarts
	pod.Containers = []cluster.PodContainerDetail{{Name: "app", State: "waiting", StateReason: "CrashLoopBackOff"}}
	return pod
}

func detailWithMembers(subject string, members ...aiops.IncidentMember) *aiops.IncidentDetail {
	detail := &aiops.IncidentDetail{Members: members}
	detail.Subject = subject
	return detail
}

// 成员按快照补状态：还在的 Pod 带状态、重启、就绪；已删除的 present=false；影响数字取工作负载副本与重启合计
func TestEnrichIncidentDetail_MembersAndImpact(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{crashPod("api-a", 6), crashPod("api-b", 4)}}
	deployment := cluster.Deployment{}
	deployment.Summary.Name, deployment.Summary.Namespace, deployment.Summary.Replicas, deployment.Summary.Available = "api", "shop", 3, 0
	snap.Deployments = []cluster.Deployment{deployment}

	detail := detailWithMembers("shop/deployment/api",
		aiops.IncidentMember{EntityKey: "shop/pod/api-a", EntityType: "pod", IsLead: true},
		aiops.IncidentMember{EntityKey: "shop/pod/api-b", EntityType: "pod"},
		aiops.IncidentMember{EntityKey: "shop/pod/api-gone", EntityType: "pod"},
	)
	detail.Headline = &aiops.IncidentHeadline{Signal: aiops.SignalContainerCrash, AffectedMembers: 2, TotalMembers: 3}
	enrichIncidentDetail(detail, snap)
	if detail.Headline.TotalMembers != 2 {
		t.Errorf("结论的总数应按当前还在的成员算（已删除的旧 Pod 不算），实际 %d", detail.Headline.TotalMembers)
	}

	a := detail.Members[0]
	if !a.Present || a.Status != "CrashLoopBackOff" || a.Restarts == nil || *a.Restarts != 6 || a.Ready != "0/1" {
		t.Errorf("还在的 Pod 应补上状态: %+v", a)
	}
	if gone := detail.Members[2]; gone.Present || gone.Status != "" || gone.Restarts != nil {
		t.Errorf("已删除的 Pod 应标 present=false 且不带状态: %+v", gone)
	}
	if detail.SubjectPresent == nil || !*detail.SubjectPresent {
		t.Errorf("Deployment 在快照里，subjectPresent 应为 true: %v", detail.SubjectPresent)
	}
	gone := detailWithMembers("shop/deployment/deleted")
	enrichIncidentDetail(gone, snap)
	if gone.SubjectPresent == nil || *gone.SubjectPresent {
		t.Errorf("已删除的 Deployment，subjectPresent 应为 false: %v", gone.SubjectPresent)
	}
	unknown := detailWithMembers("shop/logs/x")
	enrichIncidentDetail(unknown, snap)
	if unknown.SubjectPresent != nil {
		t.Errorf("快照里没有的类型应为 nil（不知道）: %v", *unknown.SubjectPresent)
	}
	impact := detail.Impact
	if impact.RestartsTotal == nil || *impact.RestartsTotal != 10 ||
		impact.DesiredReplicas == nil || *impact.DesiredReplicas != 3 || impact.AvailableReplicas == nil || *impact.AvailableReplicas != 0 {
		t.Errorf("影响数字不对: %+v", impact)
	}
}

// 主体不是工作负载时没有副本数；没有成员 Pod 时没有重启合计；快照不可用时不动
func TestEnrichIncidentDetail_NotApplicable(t *testing.T) {
	node := cluster.Node{}
	node.Summary.Name, node.Summary.Ready = "worker-1", "True"
	snap := &cluster.ClusterSnapshot{Nodes: []cluster.Node{node}}
	detail := detailWithMembers("_cluster/node/worker-1", aiops.IncidentMember{EntityKey: "_cluster/node/worker-1", EntityType: "node"})
	enrichIncidentDetail(detail, snap)
	if !detail.Members[0].Present || detail.Members[0].Status != "True" {
		t.Errorf("节点成员应补上就绪状态: %+v", detail.Members[0])
	}
	if detail.Impact.DesiredReplicas != nil || detail.Impact.RestartsTotal != nil {
		t.Errorf("不适用的影响项应为 nil: %+v", detail.Impact)
	}

	untouched := detailWithMembers("shop/deployment/api", aiops.IncidentMember{EntityKey: "shop/pod/x", EntityType: "pod"})
	enrichIncidentDetail(untouched, nil)
	if untouched.Members[0].Present {
		t.Errorf("快照不可用时成员不动: %+v", untouched)
	}
	// 影响项始终是对象（各项为 null = 不知道），⛔ 不是 null：界面直接读它的字段
	body, _ := json.Marshal(untouched)
	if !strings.Contains(string(body), `"impact":{"desiredReplicas":null,"availableReplicas":null,"restartedPods":null,"restartsTotal":null,"restartWindowSeconds":0}`) {
		t.Errorf("快照不可用时 impact 应是各项为 null 的对象: %s", body)
	}
}

func TestPodDisplayStatus(t *testing.T) {
	pod := crashPod("x", 0)
	if got := pod.DisplayStatus(); got != "CrashLoopBackOff" {
		t.Errorf("等待中的容器原因优先，得到 %s", got)
	}
	pod.Containers = []cluster.PodContainerDetail{{State: "running"}}
	if got := pod.DisplayStatus(); got != "Running" {
		t.Errorf("没有原因时用阶段，得到 %s", got)
	}
}

// 正在被删除的成员 Pod：状态写 Terminating（与 kubectl 一致），配色按过渡中
func TestEnrichIncidentDetail_TerminatingMember(t *testing.T) {
	deadline := time.Date(2026, 12, 9, 6, 7, 53, 0, time.UTC)
	pod := crashPod("api-a", 2)
	pod.Containers = []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: true}}
	pod.Summary.DeletionTimestamp = &deadline
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{pod}}
	detail := detailWithMembers("shop/deployment/api", aiops.IncidentMember{EntityKey: "shop/pod/api-a", EntityType: "pod"})
	enrichIncidentDetail(detail, snap)
	if m := detail.Members[0]; m.Status != cluster.PodStatusTerminating || m.StatusTone != aiops.MemberTonePending {
		t.Errorf("正在被删除的成员：%+v", m)
	}
}

// 入口成员带上经过它的域名（页面链接到域名详情）；按 K8s Ingress 名记的入口对不上域名，不带
func TestEnrichIncidentDetail_IngressHost(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Routes: cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/web"}})}
	detail := detailWithMembers("shop/service/web",
		aiops.IncidentMember{EntityKey: "shop/ingress/web", EntityType: "ingress", Namespace: "shop", Name: "web"},
		aiops.IncidentMember{EntityKey: "shop/ingress/web-ingress", EntityType: "ingress", Namespace: "shop", Name: "web-ingress"},
	)
	enrichIncidentDetail(detail, snap)
	if m := detail.Members[0]; m.Host != "shop.example.com" || !m.Present {
		t.Errorf("SLO 入口带域名：%+v", m)
	}
	if m := detail.Members[1]; m.Host != "" {
		t.Errorf("K8s Ingress 名的入口不带域名：%+v", m)
	}
}

// 主体是服务：同名 K8s Service 在，或链路里见过（链路名主体没有同名的 K8s Service）都算还在
func TestSubjectPresent_Service(t *testing.T) {
	snap := querytest.RenamedSnap()
	snap.OTel.APMServices = nil
	snap.OTel.ServiceWorkloads = []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-dev", Workload: "gateway"}}
	for subject, want := range map[string]bool{
		"shop/service/gateway-dev": true,  // 链路名，闲着但记着
		"shop/service/gateway":     true,  // K8s Service
		"shop/service/ghost-dev":   false, // 两边都没有
	} {
		got := subjectPresent(subject, snap)
		if got == nil || *got != want {
			t.Errorf("%s 还在不在 = %v, want %v", subject, got, want)
		}
	}
}

// 主体是定时任务、成员是 Job：Job 成员按快照写状态（失败 / 完成 / 在跑），定时任务与 Job 在不在按快照判
func TestEnrichIncidentDetail_JobMembers(t *testing.T) {
	failed := cluster.Job{Failed: 1, Conditions: []cluster.WorkloadCondition{{Type: cluster.JobConditionFailed, Status: "True", Reason: "BackoffLimitExceeded"}}}
	failed.Namespace, failed.Name, failed.OwnerKind, failed.OwnerName = "shop", "report-2900", "CronJob", "report"
	snap := &cluster.ClusterSnapshot{Jobs: []cluster.Job{failed}}
	snap.CronJobs = []cluster.CronJob{{}}
	snap.CronJobs[0].Namespace, snap.CronJobs[0].Name = "shop", "report"

	detail := detailWithMembers("shop/cronjob/report",
		aiops.IncidentMember{EntityKey: "shop/job/report-2900", EntityType: "job", Namespace: "shop", Name: "report-2900"},
		aiops.IncidentMember{EntityKey: "shop/job/report-2800", EntityType: "job", Namespace: "shop", Name: "report-2800"},
	)
	enrichIncidentDetail(detail, snap)
	if m := detail.Members[0]; !m.Present || m.Status != "Failed" || m.StatusTone != aiops.MemberToneBad {
		t.Errorf("失败的 Job：%+v", m)
	}
	if m := detail.Members[1]; m.Present {
		t.Errorf("已删掉的 Job 应 present=false：%+v", m)
	}
	if detail.SubjectPresent == nil || !*detail.SubjectPresent {
		t.Errorf("定时任务还在：%v", detail.SubjectPresent)
	}
	if got := subjectPresent("shop/cronjob/gone", snap); got == nil || *got {
		t.Errorf("不在快照里的定时任务：%v", got)
	}
	if got := subjectPresent("shop/job/report-2900", snap); got == nil || !*got {
		t.Errorf("还在的 Job：%v", got)
	}
}

// 成员 Pod 在事件开始之后才建（被删掉重建过）：标出来并给创建时刻——它的重启次数只从重建算起，之前的看不到；
// 事件开始之前就在的、创建时刻不知道的不标
func TestEnrichIncidentDetail_MemberCreatedAfterStart(t *testing.T) {
	started := time.Date(2026, 12, 9, 21, 24, 0, 0, time.UTC)
	rebuilt, old, unknown := crashPod("db-0", 0), crashPod("db-1", 7), crashPod("db-2", 1)
	rebuilt.Summary.CreatedAt = started.Add(3 * time.Minute)
	old.Summary.CreatedAt = started.Add(-48 * time.Hour)
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{rebuilt, old, unknown}}
	detail := detailWithMembers("shop/statefulset/db",
		aiops.IncidentMember{EntityKey: "shop/pod/db-0", EntityType: "pod"},
		aiops.IncidentMember{EntityKey: "shop/pod/db-1", EntityType: "pod"},
		aiops.IncidentMember{EntityKey: "shop/pod/db-2", EntityType: "pod"},
		aiops.IncidentMember{EntityKey: "shop/pod/db-gone", EntityType: "pod"},
	)
	detail.StartedAt = started
	enrichIncidentDetail(detail, snap)

	if m := detail.Members[0]; !m.CreatedAfterStart || m.CreatedAt == nil || !m.CreatedAt.Equal(started.Add(3*time.Minute)) {
		t.Errorf("事件开始后新建的应标出、带创建时刻：%+v", m)
	}
	if m := detail.Members[1]; m.CreatedAfterStart || m.CreatedAt == nil || !m.CreatedAt.Equal(started.Add(-48*time.Hour)) {
		t.Errorf("事件开始前就在的不标、照给创建时刻：%+v", m)
	}
	for _, m := range detail.Members[2:] {
		if m.CreatedAfterStart || m.CreatedAt != nil {
			t.Errorf("创建时刻不知道 / 已不在的不标：%+v", m)
		}
	}
	raw, err := json.Marshal(detail.Members[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"createdAfterStart":true`) || !strings.Contains(string(raw), `"createdAt":"2026-12-09T21:27:00Z"`) {
		t.Errorf("JSON 字段：%s", raw)
	}
}

// restartedAt 一个成员 Pod：累计重启 restarts 次，上一次结束在 at
func restartedAt(name string, restarts int32, at time.Time) cluster.Pod {
	pod := crashPod(name, restarts)
	pod.Containers[0].RestartCount = restarts
	pod.Containers[0].LastTerminationTime = at.UTC().Format(time.RFC3339)
	return pod
}

// 影响一栏的重启与总览简报同一口径：只数上一次重启在近 24 小时内（或时刻不知道）的成员 Pod，写几个、累计几次；都很久没重启时不写
func TestEnrichIncidentDetail_RestartsWithinRecentWindow(t *testing.T) {
	now := time.Now()
	recent, old, unknown := restartedAt("db-0", 3, now.Add(-time.Hour)), restartedAt("db-1", 5, now.Add(-72*time.Hour)), crashPod("db-2", 2)
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{recent, old, unknown, crashPod("db-3", 0)}}
	detail := detailWithMembers("shop/statefulset/db",
		aiops.IncidentMember{EntityKey: "shop/pod/db-0", EntityType: "pod"},
		aiops.IncidentMember{EntityKey: "shop/pod/db-1", EntityType: "pod"},
		aiops.IncidentMember{EntityKey: "shop/pod/db-2", EntityType: "pod"},
		aiops.IncidentMember{EntityKey: "shop/pod/db-3", EntityType: "pod"},
	)
	enrichIncidentDetail(detail, snap)
	im := detail.Impact
	if im.RestartedPods == nil || *im.RestartedPods != 2 || im.RestartsTotal == nil || *im.RestartsTotal != 5 || im.RestartWindowSeconds != 86400 {
		t.Errorf("24 小时内与时刻不知道的数进去、3 天前的不数：pods=%v total=%v window=%d", im.RestartedPods, im.RestartsTotal, im.RestartWindowSeconds)
	}
	if m := detail.Members[1]; m.Restarts == nil || *m.Restarts != 5 {
		t.Errorf("成员表照旧写各自的累计重启：%+v", m)
	}

	longAgo := detailWithMembers("shop/statefulset/db", aiops.IncidentMember{EntityKey: "shop/pod/db-1", EntityType: "pod"})
	enrichIncidentDetail(longAgo, snap)
	if longAgo.Impact.RestartedPods != nil || longAgo.Impact.RestartsTotal != nil {
		t.Errorf("都很久没重启：不写这一句：%+v", longAgo.Impact)
	}
}
