package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/machines/items"
	"AtlHyper/atlhyper_master_v2/machines/scripts"
	"AtlHyper/model_v3/machine"
)

func scriptWith(kind machine.ScriptKind, name string, results ...machine.RunResult) scripts.Script {
	s := scripts.Script{Entry: items.Entry[scripts.Record]{Ref: items.Ref{Kind: string(kind), Name: name}}, Judging: scripts.JudgingOn}
	for i, r := range results {
		s.State.Runs = append(s.State.Runs, scripts.Run{Start: machineNow.Add(time.Duration(i-10) * time.Hour), Result: r})
	}
	return s
}

// 几样都有时写最要紧的；正在跑的不盖掉上一次的失败；机器上已经没有了的不列；计数里系统自带的只算失败的
func TestScriptViews(t *testing.T) {
	const ok, failed, running, unknown = machine.RunOK, machine.RunFailed, machine.RunRunning, machine.RunUnknown
	late := scriptWith(machine.ScriptCron, "late", ok)
	late.Late, late.Every, late.Expected = true, time.Hour, machineNow
	paused := scriptWith(machine.ScriptTimer, "paused", failed)
	paused.State.Paused = true
	builtin := scriptWith(machine.ScriptTimer, "fwupd-refresh", failed)
	builtin.Builtin = true
	quiet := scriptWith(machine.ScriptTimer, "logrotate", ok)
	quiet.Builtin = true
	gone := scriptWith(machine.ScriptTimer, "gone", failed)
	gone.Gone = true
	want := map[string]model.ScriptState{"ok": model.ScriptOK, "failed": model.ScriptFailed, "again": model.ScriptFailed, "running": model.ScriptRunning, "unknown": model.ScriptUnknown,
		"never": model.ScriptNever, "late": model.ScriptLate, "paused": model.ScriptPaused, "fwupd-refresh": model.ScriptFailed, "logrotate": model.ScriptOK}
	views, counts := scriptViews([]scripts.Script{scriptWith(machine.ScriptTimer, "ok", failed, ok), scriptWith(machine.ScriptTimer, "failed", ok, failed), scriptWith(machine.ScriptTimer, "again", failed, running),
		scriptWith(machine.ScriptTimer, "running", ok, running), scriptWith(machine.ScriptTimer, "unknown", unknown), scriptWith(machine.ScriptTimer, "never"), late, paused, gone, builtin, quiet})
	if len(views) != len(want) || *counts != (model.MachineScriptCounts{Own: 8, Failed: 3, Late: 1}) {
		t.Errorf("%d 个，%+v", len(views), counts)
	}
	for _, v := range views {
		if v.State != want[v.Name] {
			t.Errorf("%s 是 %s，要 %s", v.Name, v.State, want[v.Name])
		}
		if v.Name == "ok" && (v.Runs != 2 || v.Failures != 1 || v.EverySeconds != nil || v.ExpectedAt != nil) {
			t.Errorf("%+v", v)
		}
	}
	if views, counts := scriptViews(nil); counts != nil || views == nil {
		t.Errorf("一个都没有看到过：%v %v", views, counts)
	}
}
