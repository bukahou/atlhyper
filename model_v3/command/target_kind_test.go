package command

import "testing"

// 写动作对三种工作负载做；DaemonSet 没有副本数，不能扩缩；别的类型一律拒绝
func TestCheckTargetKind(t *testing.T) {
	for _, a := range []string{ActionScale, ActionRestart, ActionUpdateImage, ActionSetResources} {
		for _, k := range []string{"Deployment", "StatefulSet"} {
			if err := CheckTargetKind(a, k); err != nil {
				t.Errorf("%s 对 %s 应可以：%v", a, k, err)
			}
		}
		for _, k := range []string{"", "Pod", "ReplicaSet", "deployment"} {
			if err := CheckTargetKind(a, k); err == nil {
				t.Errorf("%s 对 %q 应拒绝", a, k)
			}
		}
	}
	for _, a := range []string{ActionRestart, ActionUpdateImage, ActionSetResources} {
		if err := CheckTargetKind(a, "DaemonSet"); err != nil {
			t.Errorf("%s 对 DaemonSet 应可以：%v", a, err)
		}
	}
	if err := CheckTargetKind(ActionScale, "DaemonSet"); err == nil {
		t.Error("DaemonSet 不能扩缩")
	}
	if err := CheckTargetKind(ActionGetLogs, "Pod"); err != nil {
		t.Errorf("名单外的动作不限：%v", err)
	}
}

func TestParseParamsStrict_RejectsUnknownFields(t *testing.T) {
	var p ScaleParams
	if err := ParseParamsStrict(map[string]any{"replicas": float64(2), "force": true}, &p); err == nil {
		t.Error("多出的字段应拒绝")
	}
	if err := ParseParamsStrict(map[string]any{"replicas": float64(2)}, &p); err != nil || p.Replicas == nil || *p.Replicas != 2 {
		t.Errorf("正常字段：%+v %v", p, err)
	}
}
