package actions

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func ptr32(v int32) *int32 { return &v }

func workloadSnap() *cluster.ClusterSnapshot {
	tpl := func(image string) cluster.PodTemplate {
		return cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: image, Requests: map[string]string{"memory": "256Mi"}, Limits: map[string]string{"memory": "512Mi"}}}}
	}
	return &cluster.ClusterSnapshot{
		StatefulSets: []cluster.StatefulSet{{
			Summary:  cluster.StatefulSetSummary{Name: "db", Namespace: "data", Replicas: 3, Ready: 3, Updated: 2, Available: 3},
			Spec:     cluster.StatefulSetSpec{Replicas: ptr32(3)},
			Template: tpl("pg:15"),
		}},
		DaemonSets: []cluster.DaemonSet{{
			Summary:  cluster.DaemonSetSummary{Name: "agent", Namespace: "ops", DesiredNumberScheduled: 4, NumberAvailable: 4, UpdatedNumberScheduled: 4},
			Template: tpl("agent:1"),
		}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Name: "db-0", Namespace: "data", OwnerKind: "StatefulSet", OwnerName: "db"},
			Containers: []cluster.PodContainerDetail{{Name: "app", LastTerminationTime: "2026-12-04T01:05:00Z"}}}},
	}
}

func change(kind, target string) model.PlanChange {
	ns, name := "data", "db"
	if target == "DaemonSet" {
		ns, name = "ops", "agent"
	}
	return model.PlanChange{Kind: kind, Target: model.PlanTarget{Kind: target, Namespace: ns, Name: name}, Container: "app"}
}

// StatefulSet、DaemonSet 与 Deployment 同一套口径：改前的值、现在的值、达标判断
func TestWorkloadKinds(t *testing.T) {
	snap := workloadSnap()

	sc := change(model.ChangeScale, "StatefulSet")
	sc.Replicas = ptr32(5)
	if b := beforeOf(snap, sc); b == nil || b.Replicas == nil || *b.Replicas != 3 {
		t.Errorf("StatefulSet 改副本数前是 3：%+v", b)
	}
	img := change(model.ChangeUpdateImage, "DaemonSet")
	img.Image = "agent:2"
	if b := beforeOf(snap, img); b == nil || b.Image != "agent:1" {
		t.Errorf("DaemonSet 换镜像前：%+v", b)
	}
	res := change(model.ChangeSetResources, "StatefulSet")
	res.Limits = map[string]string{"memory": "512Mi"}
	if m, known := currentMatches(snap, res); !known || !m {
		t.Errorf("StatefulSet 现在的上限就是 512Mi：%v %v", m, known)
	}

	watch := time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC)
	crit := defaultCriteria(sc)
	// StatefulSet：只有 2 个副本换到新模板 → 期满不达标；而且观察期内有容器被终止过 → 提前不达标
	eval := func(c model.PlanChange, crit []model.PlanCriterion, due bool) (Outcome, bool) {
		o, _, missing := evaluate(snap, c, crit, watch, time.Time{}, due, nil)
		return o, missing
	}
	if v, _ := eval(sc, crit, false); v != OutcomeNotMet {
		t.Errorf("观察期内被终止过：提前不达标，实际 %v", v)
	}
	snap.Pods = nil
	if v, _ := eval(sc, crit, true); v != OutcomeNotMet {
		t.Errorf("还有副本没换到新模板：不达标，实际 %v", v)
	}
	snap.StatefulSets[0].Summary.Updated = 3
	if v, _ := eval(sc, crit, true); v != OutcomeMet {
		t.Errorf("全部换到新模板且可用：达标，实际 %v", v)
	}
	// DaemonSet 按「应调度 / 可用」判
	ds := change(model.ChangeRestart, "DaemonSet")
	if v, _ := eval(ds, defaultCriteria(ds), true); v != OutcomeMet {
		t.Errorf("DaemonSet 4/4 可用：达标，实际 %v", v)
	}
	snap.DaemonSets[0].Summary.NumberUnavailable = 1
	if v, _ := eval(ds, defaultCriteria(ds), true); v != OutcomeNotMet {
		t.Errorf("DaemonSet 有不可用的：不达标，实际 %v", v)
	}
	if _, missing := eval(change(model.ChangeRestart, "Deployment"), crit, true); !missing {
		t.Error("对象不在")
	}
	_ = modelv3.ParseCPU
}

// DaemonSet 不能扩缩，别的类型不能改：方案校验就拒绝
func TestPlanChangeKinds(t *testing.T) {
	ok := change(model.ChangeRestart, "StatefulSet")
	if err := ok.Validate(); err != nil {
		t.Errorf("StatefulSet 重启：%v", err)
	}
	sc := change(model.ChangeScale, "DaemonSet")
	sc.Replicas = ptr32(2)
	if err := sc.Validate(); err == nil {
		t.Error("DaemonSet 扩缩要拒绝")
	}
	bad := change(model.ChangeRestart, "ReplicaSet")
	if err := bad.Validate(); err == nil {
		t.Error("ReplicaSet 要拒绝")
	}
}
