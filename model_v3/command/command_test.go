package command

import "testing"

func TestIsWriteAction(t *testing.T) {
	for _, a := range []string{ActionScale, ActionRestart, ActionDelete, ActionCordon, ActionUncordon, ActionUpdateImage} {
		if !IsWriteAction(a) {
			t.Errorf("%s 应算写动作", a)
		}
	}
	for _, a := range []string{ActionGetLogs, ActionGetConfigMap, ActionGetSecret, ActionDynamic, ActionQueryTraces, ActionQueryLogs, ActionQueryMetrics, ActionQueryTraceDetail, ""} {
		if IsWriteAction(a) {
			t.Errorf("%q 不应算写动作", a)
		}
	}
	for _, a := range WriteActions() {
		if !IsValidAction(a) {
			t.Errorf("写动作 %s 不是登记过的动作", a)
		}
	}
}
