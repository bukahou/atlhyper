package insight

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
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
		"都正常":     {running("a", cluster.PodContainerDetail{Name: "app", Ready: true}), CodeResourceOK, model.ToneOK, nil},
		"拉不到镜像优先": {running("a", cluster.PodContainerDetail{Name: "app", StateReason: "CrashLoopBackOff", LastTerminationReason: "OOMKilled", RestartCount: 3}, cluster.PodContainerDetail{Name: "side", StateReason: "ImagePullBackOff"}), CodeResourcePodImagePull, model.ToneCrit, nil},
		"内存超限带上限":  {running("a", cluster.PodContainerDetail{Name: "db", StateReason: "CrashLoopBackOff", LastTerminationReason: "OOMKilled", RestartCount: 6, Limits: map[string]string{"memory": "512Mi"}}), CodeResourcePodOOM, model.ToneCrit, []string{CodeResourceMemoryLimit}},
		"反复退出带原因":  {running("a", cluster.PodContainerDetail{Name: "app", StateReason: "CrashLoopBackOff", LastTerminationReason: "Error", RestartCount: 2}), CodeResourcePodCrashLoop, model.ToneCrit, []string{CodeResourceLastExit}},
		"还没起来":     {cluster.Pod{Status: cluster.PodStatus{Phase: "Pending"}}, CodeResourcePodPending, model.ToneWarn, nil},
		"没就绪":      {running("a", cluster.PodContainerDetail{Name: "app"}), CodeResourcePodNotReady, model.ToneWarn, nil},
		"重启过现在正常":  {running("a", cluster.PodContainerDetail{Name: "app", Ready: true, RestartCount: 1, LastTerminationReason: "Error"}), CodeResourcePodRestarted, model.ToneWarn, []string{CodeResourceLastExit}},
		"已经跑完":     {cluster.Pod{Status: cluster.PodStatus{Phase: "Succeeded"}, Containers: []cluster.PodContainerDetail{{Name: "job"}}}, CodeResourceOK, model.ToneOK, nil},
	} {
		got := podInsight(&c.pod)
		if got.Headline.Code != c.code || got.Tone != c.tone {
			t.Errorf("%s：%s %s", name, got.Headline.Code, got.Tone)
		}
		if len(got.Detail) != len(c.detail) || (len(c.detail) > 0 && got.Detail[0].Code != c.detail[0]) {
			t.Errorf("%s：补充句 %+v", name, got.Detail)
		}
	}
}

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
	got, err := resourceInsight(snap, resourceKey{"deployment", "shop", "web"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Headline.Code != CodeResourceWorkloadDegraded || got.Tone != model.ToneWarn {
		t.Fatalf("粗体：%+v %s", got.Headline, got.Tone)
	}
	if len(got.Detail) != 1 || got.Detail[0].Params["pod"] != "web-1-b" || got.Detail[0].Params["issue"] != IssueCrashLoop {
		t.Errorf("只指出影响服务的那个（重启过但现在正常的、别的命名空间的不算）：%+v", got.Detail)
	}
	if len(got.Actions) != 1 || got.Actions[0].Code != ActionViewPod || got.Actions[0].Target.Ref != "shop/web-1-b" {
		t.Errorf("按钮：%+v", got.Actions)
	}
}

func TestResourceInsight_OtherKindsAndMissing(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Jobs: []cluster.Job{{CommonMeta: model_v3.CommonMeta{Namespace: "ops", Name: "backup"}, Failed: 1}}}
	if got, _ := resourceInsight(snap, resourceKey{"job", "ops", "backup"}); got.Headline.Code != CodeResourceJobFailed || got.Tone != model.ToneCrit {
		t.Errorf("Job 失败：%+v", got)
	}
	if got, _ := resourceInsight(snap, resourceKey{"configmap", "ops", "x"}); got.Headline.Code != CodeResourceNoJudgement || got.Tone != model.ToneUnknown {
		t.Errorf("没有规则的类型如实说：%+v", got)
	}
	if _, err := resourceInsight(snap, resourceKey{"pod", "ops", "nope"}); err != ErrNotFound {
		t.Errorf("找不到对象：%v", err)
	}
}
