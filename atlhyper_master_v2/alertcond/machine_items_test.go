package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

func failedScript(script string, since time.Time) aiops.MachineTrouble {
	code := 1
	return aiops.MachineTrouble{Detector: aiops.DetectorScriptFailed, ClusterID: "c1", Kind: aiops.EntityMachineScript, Target: "report-vm/" + script, Since: since, Value: 1,
		Script: &aiops.ScriptTrouble{Machine: "report-vm", Script: script, Since: since, LastAt: since, ExitCode: &code}}
}

// 失败了：马上开事件，中，主体是那台机器上的那个脚本；跑成功一分钟后写恢复，说得出是哪一个；别的脚本没有事件
func TestScriptFailed_Lifecycle(t *testing.T) {
	h, source, _ := machineHarness(t)
	since := h.clock.Add(-time.Minute)
	source.troubles.now = []aiops.MachineTrouble{failedScript("nightly-report", since)}
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 2 || k[0] != aiops.TransitionCreated || k[1] != aiops.TransitionEscalated {
		t.Fatalf("要开事件并升级：%v", k)
	}
	tr := h.sink.transitions[1]
	if tr.Severity != severity.Medium || tr.SubjectKey != "_cluster/machine_script/report-vm/nightly-report" || tr.Detector == nil || tr.Detector.Script == nil || *tr.Detector.Script.ExitCode != 1 || !tr.EpisodeStartedAt.Equal(since) {
		t.Errorf("变化 %+v，检测 %+v", tr, tr.Detector)
	}
	if namespace, _, name := aiops.SplitEntityKey(tr.SubjectKey); namespace != "" || name != "report-vm/nightly-report" {
		t.Errorf("主体拆成 %q %q：机器名不能当成命名空间", namespace, name)
	}
	if r := h.sink.risks[1]; r == nil || r.Members[0].EntityType != aiops.EntityMachineScript || r.Members[0].Name != "report-vm/nightly-report" {
		t.Errorf("成员 %+v", r)
	}
	source.troubles.now = nil
	source.troubles.blind = true
	h.advance(10 * time.Minute)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Fatalf("说不出它怎样时不当成好了：%v", k)
	}
	source.troubles.blind = false
	h.advance(30 * time.Second)
	h.advance(machineBackHold)
	k := h.sink.kinds()
	if len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
		t.Fatalf("又跑成功了：%v", k)
	}
	if d := h.sink.transitions[2].Detector; d.Target != "report-vm/nightly-report" || d.Script == nil || d.Script.Script != "nightly-report" || d.Script.Over != "" {
		t.Errorf("恢复的那一次 %+v", d)
	}
}

// 两个脚本各开各的；没按时跑的也开；有人让它不提醒的，写明不是因为好了
func TestScripts_OneIncidentEach(t *testing.T) {
	h, source, _ := machineHarness(t)
	late := failedScript("sync-orders", h.clock)
	late.Detector, late.Script.EverySeconds = aiops.DetectorScriptLate, 3600
	source.troubles.now = []aiops.MachineTrouble{failedScript("nightly-report", h.clock), late}
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 4 {
		t.Fatalf("两个脚本：%v", k)
	}
	source.troubles = fakeTroubles{over: aiops.ItemOverQuiet}
	h.advance(30 * time.Second)
	h.advance(machineBackHold)
	recovered := 0
	for _, tr := range h.sink.transitions[4:] {
		if tr.Kind == aiops.TransitionRecoveryStarted {
			if recovered++; tr.Detector.Script.Over != aiops.ItemOverQuiet {
				t.Errorf("%+v", tr.Detector.Script)
			}
		}
	}
	if recovered != 2 {
		t.Errorf("恢复了 %d 起", recovered)
	}
}

// 关着时不开新的；主控重启之后接着管，那时只记得是哪一个
func TestScripts_SwitchAndRestart(t *testing.T) {
	h, source, gate := machineHarness(t)
	gate.off[model.DetectorScriptFailed] = true
	source.troubles.now = []aiops.MachineTrouble{failedScript("backup", h.clock)}
	if h.advance(0); len(h.sink.kinds()) != 0 {
		t.Fatalf("关着：%v", h.sink.kinds())
	}
	gate.off[model.DetectorScriptFailed] = false
	h.advance(30 * time.Second)
	progress, err := h.db.AlertConditions.ListProgress(context.Background())
	if err != nil || len(progress) != 1 || progress[0].DetectorTarget != "report-vm/backup" {
		t.Fatalf("进度 %+v %v", progress, err)
	}
	d := aiops.DetectorTrigger{Key: progress[0].DetectorKey, Target: progress[0].DetectorTarget}
	d.NoteMachineItem(nil, "")
	if d.Script == nil || d.Script.Machine != "report-vm" || d.Script.Script != "backup" {
		t.Errorf("重启之后 %+v", d.Script)
	}
}

// 容器停了：开事件，中，主体是那台机器上的那个容器；又跑起来了就恢复，删掉了的写明不是因为好了；重启主控之后只记得是哪一个
func TestContainerStopped_Lifecycle(t *testing.T) {
	stopped := func(since time.Time) []aiops.MachineTrouble {
		return []aiops.MachineTrouble{{Detector: aiops.DetectorContainerStopped, ClusterID: "c1", Kind: aiops.EntityMachineContainer, Target: "shop-docker/shop-worker", Since: since, Value: 1,
			Container: &aiops.ContainerTrouble{Machine: "shop-docker", Container: "shop-worker", Image: "shop/worker:2", Since: since, RanFor: 86400}}}
	}
	for name, over := range map[string]string{"又跑起来了": "", "删掉了": aiops.ItemOverGone} {
		h, source, _ := machineHarness(t)
		source.troubles.now = stopped(h.clock.Add(-5 * time.Minute))
		h.advance(0)
		if k := h.sink.kinds(); len(k) != 2 || k[1] != aiops.TransitionEscalated {
			t.Fatalf("%s：要开事件并升级：%v", name, k)
		}
		if tr := h.sink.transitions[1]; tr.Severity != severity.Medium || tr.SubjectKey != "_cluster/machine_container/shop-docker/shop-worker" || tr.Detector.Container == nil || tr.Detector.Script != nil {
			t.Errorf("%s：%+v %+v", name, tr, tr.Detector)
		}
		source.troubles = fakeTroubles{over: over}
		h.advance(30 * time.Second)
		h.advance(machineBackHold)
		if k := h.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
			t.Fatalf("%s：%v", name, k)
		}
		if c := h.sink.transitions[2].Detector.Container; c == nil || c.Container != "shop-worker" || c.Image != "shop/worker:2" || c.Over != over {
			t.Errorf("%s：恢复的那一次 %+v", name, c)
		}
	}
	d := aiops.DetectorTrigger{Key: aiops.DetectorContainerStopped, Target: "shop-docker/shop-worker"}
	if d.NoteMachineItem(nil, ""); d.Container == nil || d.Container.Machine != "shop-docker" || d.Container.Container != "shop-worker" {
		t.Errorf("重启之后 %+v", d.Container)
	}
}
