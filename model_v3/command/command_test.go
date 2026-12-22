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

// 登记过的每个动作都要分清读写：会改集群的恰好是这几个（历史写不进时不下发的就是它们）
func TestEveryActionClassifiedAsReadOrWrite(t *testing.T) {
	wantWrite := map[string]bool{ActionScale: true, ActionRestart: true, ActionDelete: true, ActionCordon: true,
		ActionUncordon: true, ActionUpdateImage: true, ActionSetResources: true}
	for action := range actionSources {
		if IsWriteAction(action) != wantWrite[action] {
			t.Errorf("%s：IsWriteAction=%v，期望 %v", action, IsWriteAction(action), wantWrite[action])
		}
	}
	for action := range wantWrite {
		if !IsValidAction(action) {
			t.Errorf("写动作 %s 没登记", action)
		}
	}
}
