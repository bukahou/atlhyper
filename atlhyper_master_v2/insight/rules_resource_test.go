package insight

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/phrases"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func TestParseResourceKey(t *testing.T) {
	for key, want := range map[string]resourceKey{
		"pod:shop/checkout-0": {"pod", "shop", "checkout-0"},
		"persistentvolume:pv": {"persistentvolume", "", "pv"},
	} {
		if got, ok := parseResourceKey(key); !ok || got != want {
			t.Errorf("%s：%+v %v", key, got, ok)
		}
	}
	for _, bad := range []string{"", "pod", "pod:", ":a/b", "pod:/b", "pod:a/"} {
		if _, ok := parseResourceKey(bad); ok {
			t.Errorf("%q 应当不合法", bad)
		}
	}
}

func running(name string, cs ...cluster.PodContainerDetail) cluster.Pod {
	return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name}, Status: cluster.PodStatus{Phase: "Running"}, Containers: cs}
}

func TestPodInsight(t *testing.T) {
	for name, c := range map[string]struct {
		pod    cluster.Pod
		code   string
		tone   model.Tone
		detail []string
	}{
		"都正常":     {running("a", cluster.PodContainerDetail{Name: "app", Ready: true}), phrases.CodeResourceOK, model.ToneOK, nil},
		"拉不到镜像优先": {running("a", cluster.PodContainerDetail{Name: "app", StateReason: "CrashLoopBackOff", LastTerminationReason: "OOMKilled", RestartCount: 3}, cluster.PodContainerDetail{Name: "side", StateReason: "ImagePullBackOff"}), phrases.CodeResourcePodImagePull, model.ToneCrit, nil},
		"内存超限带上限": {running("a", cluster.PodContainerDetail{Name: "db", StateReason: "CrashLoopBackOff", LastTerminationReason: "OOMKilled", RestartCount: 6, Limits: map[string]string{"memory": "512Mi"}}), phrases.CodeResourcePodOOM, model.ToneCrit, []string{phrases.CodeResourceMemoryLimit}},
		"反复退出带原因": {running("a", cluster.PodContainerDetail{Name: "app", StateReason: "CrashLoopBackOff", LastTerminationReason: "Error", RestartCount: 2}), phrases.CodeResourcePodCrashLoop, model.ToneCrit, []string{phrases.CodeResourceLastExit}},
		"还没起来":    {cluster.Pod{Status: cluster.PodStatus{Phase: "Pending"}}, phrases.CodeResourcePodPending, model.ToneWarn, nil},
		"没就绪":     {running("a", cluster.PodContainerDetail{Name: "app"}), phrases.CodeResourcePodNotReady, model.ToneWarn, nil},
		"重启过现在正常": {running("a", cluster.PodContainerDetail{Name: "app", Ready: true, RestartCount: 1, LastTerminationReason: "Error"}), phrases.CodeResourcePodRestarted, model.ToneWarn, []string{phrases.CodeResourceLastExit}},
		"已经跑完":    {cluster.Pod{Status: cluster.PodStatus{Phase: "Succeeded"}, Containers: []cluster.PodContainerDetail{{Name: "job"}}}, phrases.CodeResourceOK, model.ToneOK, nil},
	} {
		got := podInsight(&c.pod, time.Now())
		if got.Headline.Code != c.code || got.Tone != c.tone {
			t.Errorf("%s：%s %s", name, got.Headline.Code, got.Tone)
		}
		if len(got.Detail) != len(c.detail) || (len(c.detail) > 0 && got.Detail[0].Code != c.detail[0]) {
			t.Errorf("%s：补充句 %+v", name, got.Detail)
		}
	}
}

// 上一次因内存超限被终止：RecentTerminationWindow 内照旧标红；更早的写明时刻、不标红；时刻不知道的照旧标红
func TestPodInsight_OOMByTime(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	oomAt := func(at string) cluster.Pod {
		return running("a", cluster.PodContainerDetail{Name: "db", Ready: true, RestartCount: 2, LastTerminationReason: "OOMKilled", LastTerminationTime: at,
			Limits: map[string]string{"memory": "512Mi"}})
	}
	recent := podInsight(ptr(oomAt(now.Add(-3*time.Hour).Format(time.RFC3339))), now)
	if recent.Headline.Code != phrases.CodeResourcePodOOM || recent.Tone != model.ToneCrit {
		t.Errorf("3 小时前：%s %s", recent.Headline.Code, recent.Tone)
	}
	edge := podInsight(ptr(oomAt(now.Add(-RecentTerminationWindow).Format(time.RFC3339))), now)
	if edge.Headline.Code != phrases.CodeResourcePodOOM || edge.Tone != model.ToneCrit {
		t.Errorf("正好 24 小时：%s %s", edge.Headline.Code, edge.Tone)
	}
	earlier := podInsight(ptr(oomAt("2026-12-07T08:00:00Z")), now)
	if earlier.Headline.Code != phrases.CodeResourcePodOOMEarlier || earlier.Tone == model.ToneCrit {
		t.Errorf("两天前：%s %s", earlier.Headline.Code, earlier.Tone)
	}
	if earlier.Headline.Params["at"] != "2026-12-07T08:00:00Z" || earlier.Headline.Params["container"] != "db" || earlier.Headline.Params["restarts"] != int32(2) {
		t.Errorf("两天前的参数：%+v", earlier.Headline.Params)
	}
	if len(earlier.Detail) != 1 || earlier.Detail[0].Code != phrases.CodeResourceMemoryLimit {
		t.Errorf("两天前也带内存上限：%+v", earlier.Detail)
	}
	unknown := podInsight(ptr(oomAt("")), now)
	if unknown.Headline.Code != phrases.CodeResourcePodOOM || unknown.Tone != model.ToneCrit {
		t.Errorf("时刻不知道：%s %s", unknown.Headline.Code, unknown.Tone)
	}
	// 现在没就绪的仍先说没就绪
	notReady := oomAt("2026-12-07T08:00:00Z")
	notReady.Containers[0].Ready = false
	if got := podInsight(&notReady, now); got.Headline.Code != phrases.CodeResourcePodNotReady {
		t.Errorf("两天前 OOM、现在没就绪：%s", got.Headline.Code)
	}
}

// 工作负载抽屉指出有问题的 Pod：更早因内存超限被终止、现在正常的不算；24 小时内的照旧算
func TestWorkloadInsight_OldOOMNotBadPod(t *testing.T) {
	now := time.Now()
	replicas := int32(2)
	pod := func(name, at string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name, OwnerKind: "ReplicaSet", OwnerName: "web-1"}, Status: cluster.PodStatus{Phase: "Running"},
			Containers: []cluster.PodContainerDetail{{Name: "app", Ready: true, RestartCount: 1, LastTerminationReason: "OOMKilled", LastTerminationTime: at}}}
	}
	snap := func(p cluster.Pod) *cluster.ClusterSnapshot {
		return &cluster.ClusterSnapshot{
			Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "web", Replicas: 2, Ready: 2, Updated: 2, Available: 2}, Spec: cluster.DeploymentSpec{Replicas: &replicas}}},
			ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "web-1", OwnerKind: "Deployment", OwnerName: "web"}}},
			Pods:        []cluster.Pod{p},
		}
	}
	old, _ := resourceInsight(snap(pod("web-1-a", now.Add(-48*time.Hour).UTC().Format(time.RFC3339))), resourceKey{"deployment", "shop", "web"}, nil, now)
	if len(old.Detail) != 0 || old.Tone == model.ToneCrit {
		t.Errorf("两天前 OOM：%+v %s", old.Detail, old.Tone)
	}
	recent, _ := resourceInsight(snap(pod("web-1-a", now.Add(-time.Hour).UTC().Format(time.RFC3339))), resourceKey{"deployment", "shop", "web"}, nil, now)
	if len(recent.Detail) != 1 || recent.Detail[0].Params["issue"] != phrases.IssueOOM || recent.Tone != model.ToneCrit {
		t.Errorf("1 小时前 OOM：%+v %s", recent.Detail, recent.Tone)
	}
}

func ptr[T any](v T) *T { return &v }

func TestWorkloadInsight_PointsAtBadPod(t *testing.T) {
	replicas := int32(2)
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "web", Replicas: 2, Ready: 1, Updated: 2}, Spec: cluster.DeploymentSpec{Replicas: &replicas}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "web-1", OwnerKind: "Deployment", OwnerName: "web"}}},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "web-1-a", OwnerKind: "ReplicaSet", OwnerName: "web-1"}, Status: cluster.PodStatus{Phase: "Running"}, Containers: []cluster.PodContainerDetail{{Name: "app", Ready: true, RestartCount: 4}}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "web-1-b", OwnerKind: "ReplicaSet", OwnerName: "web-1"}, Status: cluster.PodStatus{Phase: "Running"}, Containers: []cluster.PodContainerDetail{{Name: "app", StateReason: "CrashLoopBackOff"}}},
			{Summary: cluster.PodSummary{Namespace: "other", Name: "web-1-c", OwnerKind: "ReplicaSet", OwnerName: "web-1"}, Status: cluster.PodStatus{Phase: "Pending"}},
		},
	}
	got, err := resourceInsight(snap, resourceKey{"deployment", "shop", "web"}, nil, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got.Headline.Code != phrases.CodeResourceWorkloadDegraded || got.Tone != model.ToneWarn {
		t.Fatalf("粗体：%+v %s", got.Headline, got.Tone)
	}
	if len(got.Detail) != 1 || got.Detail[0].Params["pod"] != "web-1-b" || got.Detail[0].Params["issue"] != phrases.IssueCrashLoop {
		t.Errorf("只指出影响服务的那个（重启过但现在正常的、别的命名空间的不算）：%+v", got.Detail)
	}
	if len(got.Actions) != 1 || got.Actions[0].Code != phrases.ActionViewPod || got.Actions[0].Target.Ref != "shop/web-1-b" {
		t.Errorf("按钮：%+v", got.Actions)
	}
}

func TestResourceInsight_OtherKindsAndMissing(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Jobs: []cluster.Job{{CommonMeta: model_v3.CommonMeta{Namespace: "ops", Name: "backup"}, Failed: 1, Conditions: []cluster.WorkloadCondition{{Type: cluster.JobConditionFailed, Status: "True", Reason: "BackoffLimitExceeded"}}}}}
	if got, _ := resourceInsight(snap, resourceKey{"job", "ops", "backup"}, nil, time.Now()); got.Headline.Code != phrases.CodeResourceJobFailed || got.Tone != model.ToneCrit {
		t.Errorf("Job 失败：%+v", got)
	}
	if got, _ := resourceInsight(snap, resourceKey{"configmap", "ops", "x"}, nil, time.Now()); got.Headline.Code != phrases.CodeResourceNoJudgement || got.Tone != model.ToneUnknown {
		t.Errorf("没有规则的类型如实说：%+v", got)
	}
	if _, err := resourceInsight(snap, resourceKey{"pod", "ops", "nope"}, nil, time.Now()); err != ErrNotFound {
		t.Errorf("找不到对象：%v", err)
	}
}

// E20：在跑的 Job 对照进行中的事件（开始时间相差 15 分钟以内的点名）、比平时慢一倍以上的说出来
func TestResourceInsight_JobAgainstIncidents(t *testing.T) {
	now := time.Date(2026, 12, 2, 14, 30, 0, 0, time.UTC)
	start := now.Add(-62 * time.Minute)
	done := func(name string, secs int) cluster.Job {
		s := now.Add(-24 * time.Hour)
		e := s.Add(time.Duration(secs) * time.Second)
		return cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "data", Name: name, OwnerKind: "CronJob", OwnerName: "sync"}, Complete: true, Succeeded: 1, StartTime: &s, FinishTime: &e}
	}
	snap := &cluster.ClusterSnapshot{Jobs: []cluster.Job{
		{CommonMeta: model_v3.CommonMeta{Namespace: "data", Name: "sync-3", OwnerKind: "CronJob", OwnerName: "sync"}, Active: 1, StartTime: &start},
		done("sync-1", 720), done("sync-2", 660),
	}}
	active := []*aiops.Incident{
		{ID: "inc-1", SubjectName: "inventory-db", StartedAt: start.Add(5 * time.Minute)},
		{ID: "inc-2", SubjectName: "far-away", StartedAt: start.Add(3 * time.Hour)},
	}
	got, err := resourceInsight(snap, resourceKey{"job", "data", "sync-3"}, active, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Headline.Code != phrases.CodeResourceJobSlow || got.Tone != model.ToneWarn {
		t.Errorf("比平时慢：%+v", got.Headline)
	}
	if len(got.Detail) != 1 || got.Detail[0].Code != phrases.CodeResourceJobNearIncident || got.Detail[0].Params["subject"] != "inventory-db" {
		t.Errorf("对照事件：%+v", got.Detail)
	}
	if len(got.Actions) != 1 || got.Actions[0].Code != phrases.ActionViewIncident || got.Actions[0].Target.Ref != "inc-1" {
		t.Errorf("按钮：%+v", got.Actions)
	}
}

func TestResourceInsight_CronJobAndStatusKinds(t *testing.T) {
	now := time.Now()
	start := now.Add(-time.Hour)
	snap := &cluster.ClusterSnapshot{
		CronJobs:               []cluster.CronJob{{CommonMeta: model_v3.CommonMeta{Namespace: "ops", Name: "backup"}}, {CommonMeta: model_v3.CommonMeta{Namespace: "ops", Name: "paused"}, Suspend: true}},
		Jobs:                   []cluster.Job{{CommonMeta: model_v3.CommonMeta{Namespace: "ops", Name: "backup-1", OwnerKind: "CronJob", OwnerName: "backup"}, Failed: 2, Conditions: []cluster.WorkloadCondition{{Type: cluster.JobConditionFailed, Status: "True", Reason: "BackoffLimitExceeded"}}, StartTime: &start}},
		PersistentVolumeClaims: []cluster.PersistentVolumeClaim{{CommonMeta: model_v3.CommonMeta{Namespace: "ops", Name: "data"}, Phase: "Pending"}},
	}
	if got, _ := resourceInsight(snap, resourceKey{"cronjob", "ops", "backup"}, nil, now); got.Headline.Code != phrases.CodeResourceCronJobLastFailed || got.Tone != model.ToneCrit {
		t.Errorf("上一次失败：%+v", got)
	}
	if got, _ := resourceInsight(snap, resourceKey{"cronjob", "ops", "paused"}, nil, now); got.Headline.Code != phrases.CodeResourceCronJobSuspended {
		t.Errorf("暂停：%+v", got)
	}
	got, _ := resourceInsight(snap, resourceKey{"persistentvolumeclaim", "ops", "data"}, nil, now)
	if got.Headline.Code != phrases.CodeResourceStatus || got.Tone != model.ToneWarn || got.Headline.Params["state"] != "pending" || got.Headline.Params["kind"] != "persistentvolumeclaim" {
		t.Errorf("按状态：%+v", got)
	}
}

// 计划内的中断不拿来对照 Job：它为什么断已经知道；转成正常故障后照常点名
func TestBuildResource_JobIgnoresExpected(t *testing.T) {
	start := time.Now().Add(-10 * time.Minute)
	snap := &cluster.ClusterSnapshot{Jobs: []cluster.Job{{CommonMeta: model_v3.CommonMeta{Namespace: "data", Name: "sync-3"}, Active: 1, StartTime: &start}}}
	inc := &aiops.Incident{ID: "inc-1", SubjectName: "checkout", StartedAt: start.Add(time.Minute), Expected: &aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout}}
	src := snapSource{snap: snap, incidents: []*aiops.Incident{inc}}
	lines := func() int {
		got, err := buildResource(context.Background(), src, Request{ClusterID: "c1", Key: "job:data/sync-3"})
		if err != nil {
			t.Fatal(err)
		}
		return len(got.Detail)
	}
	if n := lines(); n != 0 {
		t.Errorf("计划内的不点名：%d 句", n)
	}
	now := time.Now()
	inc.Expected.OverdueAt = &now
	if n := lines(); n != 1 {
		t.Errorf("转成正常故障后点名：%d 句", n)
	}
}
