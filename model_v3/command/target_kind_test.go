package command

import "testing"

func TestCheckTargetKind(t *testing.T) {
	for _, a := range []string{ActionScale, ActionRestart, ActionUpdateImage, ActionSetResources} {
		if err := CheckTargetKind(a, "Deployment"); err != nil {
			t.Errorf("%s 对 Deployment 应可以：%v", a, err)
		}
		for _, k := range []string{"", "StatefulSet", "DaemonSet", "Pod"} {
			if err := CheckTargetKind(a, k); err == nil {
				t.Errorf("%s 对 %q 应拒绝", a, k)
			}
		}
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
