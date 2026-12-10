package model

import (
	"reflect"
	"testing"

	"AtlHyper/model_v3/command"
)

func problemRows(ps []command.Problem) (out []string) {
	for _, p := range ps {
		out = append(out, p.Field+":"+p.Code+":"+p.Value)
	}
	return out
}

// 改动的各处一次列全：对象、容器、每个资源项（Field 是改动里的位置）
func TestPlanChange_ProblemsListsAll(t *testing.T) {
	two := int32(2)
	for name, c := range map[string]struct {
		change PlanChange
		want   []string
	}{
		"名字带命名空间、没写容器、单位写成 MiB": {
			PlanChange{Kind: ChangeSetResources, Target: PlanTarget{Kind: "Deployment", Namespace: "atlhyper-dev", Name: "atlhyper-dev/plan-sandbox"},
				Requests: map[string]string{"cpu": ""}, Limits: map[string]string{"memory": "64MiB"}},
			[]string{"target.name:invalid_name:atlhyper-dev/plan-sandbox", "container:required:", "requests.cpu:invalid_quantity:", "limits.memory:invalid_quantity:64MiB"},
		},
		"对象类型大小写不对": {
			PlanChange{Kind: ChangeSetResources, Target: PlanTarget{Kind: "deployment", Namespace: "ns", Name: "web"}, Container: "web", Limits: map[string]string{"memory": "64Mi"}},
			[]string{"target.kind:" + ChangeProblemTargetKind + ":deployment"},
		},
		"DaemonSet 不能调副本": {
			PlanChange{Kind: ChangeScale, Target: PlanTarget{Kind: "DaemonSet", Namespace: "ns", Name: "agent"}, Replicas: &two},
			[]string{"target.kind:" + ChangeProblemTargetKind + ":DaemonSet"},
		},
		"没写命名空间与名字": {
			PlanChange{Kind: ChangeRestart, Target: PlanTarget{Kind: "Deployment"}},
			[]string{"target.namespace:required:", "target.name:required:"},
		},
		"不认得的改动类型": {
			PlanChange{Kind: "resize", Target: PlanTarget{Kind: "Deployment", Namespace: "ns", Name: "web"}},
			[]string{"kind:" + ChangeProblemUnknownKind + ":resize"},
		},
		"回到上一次的镜像带了别的": {
			PlanChange{Kind: ChangeRollbackImage, Target: PlanTarget{Kind: "StatefulSet", Namespace: "ns", Name: "db"}, Image: "x"},
			[]string{"target.kind:" + ChangeProblemTargetKind + ":StatefulSet", "container:required:", ":" + ChangeProblemNotForKind + ":"},
		},
		"合格": {
			PlanChange{Kind: ChangeSetResources, Target: PlanTarget{Kind: "Deployment", Namespace: "ns", Name: "web"}, Container: "web", Limits: map[string]string{"memory": "64Mi"}},
			nil,
		},
	} {
		if got := problemRows(c.change.Problems()); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s：\n got %v\nwant %v", name, got, c.want)
		}
	}
}

// Validate 返回第一处，说明与原来一字不差（建方案、执行前都用它）
func TestPlanChange_ValidateKeepsMessages(t *testing.T) {
	two := int32(2)
	for name, c := range map[string]struct {
		change PlanChange
		want   string
	}{
		"对象类型":   {PlanChange{Kind: ChangeRestart, Target: PlanTarget{Kind: "Pod", Namespace: "ns", Name: "web"}}, `target.kind 只能是 [Deployment StatefulSet DaemonSet]，收到 "Pod"`},
		"缺名字":    {PlanChange{Kind: ChangeRestart, Target: PlanTarget{Kind: "Deployment", Namespace: "ns"}}, "target.namespace 与 target.name 都要给"},
		"名字不合法":  {PlanChange{Kind: ChangeRestart, Target: PlanTarget{Kind: "Deployment", Namespace: "ns", Name: "a/b"}}, `invalid target name: "a/b"`},
		"改动类型":   {PlanChange{Kind: "resize", Target: PlanTarget{Kind: "Deployment", Namespace: "ns", Name: "web"}}, `未知的改动类型 "resize"`},
		"不能调副本":  {PlanChange{Kind: ChangeScale, Target: PlanTarget{Kind: "DaemonSet", Namespace: "ns", Name: "a"}, Replicas: &two}, `scale 只能对 [Deployment StatefulSet] 做，收到 "DaemonSet"`},
		"回滚对象":   {PlanChange{Kind: ChangeRollbackImage, Target: PlanTarget{Kind: "StatefulSet", Namespace: "ns", Name: "db"}, Container: "db"}, `rollback_image 只能对 [Deployment] 做（要有版本历史），收到 "StatefulSet"`},
		"回滚缺容器":  {PlanChange{Kind: ChangeRollbackImage, Target: PlanTarget{Kind: "Deployment", Namespace: "ns", Name: "db"}}, "rollback_image 要给 container"},
		"回滚带镜像":  {PlanChange{Kind: ChangeRollbackImage, Target: PlanTarget{Kind: "Deployment", Namespace: "ns", Name: "db"}, Container: "db", Image: "x"}, "rollback_image 只带 container（镜像由版本历史定）"},
		"改资源缺容器": {PlanChange{Kind: ChangeSetResources, Target: PlanTarget{Kind: "Deployment", Namespace: "ns", Name: "db"}, Limits: map[string]string{"memory": "1Gi"}}, "container is required"},
	} {
		if err := c.change.Validate(); err == nil || err.Error() != c.want {
			t.Errorf("%s：%v，要 %q", name, err, c.want)
		}
	}
	ok := PlanChange{Kind: ChangeSetResources, Target: PlanTarget{Kind: "Deployment", Namespace: "ns", Name: "web"}, Container: "web", Limits: map[string]string{"memory": "64Mi"}}
	if err := ok.Validate(); err != nil {
		t.Error(err)
	}
}
