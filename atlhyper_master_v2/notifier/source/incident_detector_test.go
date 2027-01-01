package source

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

// 外面的机器上的脚本：标题写在哪台机器、哪个脚本、退出码；好了的说好了，不是因为跑好了才结束的不说「好了」
func TestIncidentAlert_Scripts(t *testing.T) {
	code, at := 1, time.Date(2026, 1, 8, 4, 40, 0, 0, time.UTC)
	trigger := func(key, over string) *aiops.DetectorTrigger {
		return &aiops.DetectorTrigger{Key: key, Target: "report-vm/tidy.timer", Value: 1, Script: &aiops.ScriptTrouble{Machine: "report-vm", Script: "tidy.timer", Since: at, LastAt: at, ExitCode: &code, Over: over}}
	}
	container := func(over string) *aiops.DetectorTrigger {
		return &aiops.DetectorTrigger{Key: aiops.DetectorContainerStopped, Target: "shop-docker/shop-worker", Value: 1, Container: &aiops.ContainerTrouble{Machine: "shop-docker", Container: "shop-worker", Since: at, RanFor: 9 * 86400, Over: over}}
	}
	disk := func(over string) *aiops.DetectorTrigger {
		days := 12.4
		return &aiops.DetectorTrigger{Key: aiops.DetectorDiskFilling, Target: "node-1/data", Value: 84, Disk: &aiops.DiskTrouble{Host: "node-1", Mount: "/data", Role: "data", TotalBytes: 2000 << 30, LeftBytes: 310 << 30, LeftPct: 15.5, Days: &days, Over: over}}
	}
	for name, tc := range map[string]struct {
		kind        aiops.TransitionKind
		detector    *aiops.DetectorTrigger
		title, text string
		recovers    bool
	}{
		"失败了":      {aiops.TransitionEscalated, trigger(aiops.DetectorScriptFailed, ""), "机器 report-vm 的脚本 tidy 失败了，退出码 1", "01-08 04:40 UTC 跑的", false},
		"没按时跑":     {aiops.TransitionEscalated, trigger(aiops.DetectorScriptLate, ""), "机器 report-vm 的脚本 tidy 没有按时跑", "上一次在 01-08 04:40 UTC，到现在 2 小时 40 分钟", false},
		"又跑成功了":    {aiops.TransitionRecoveryStarted, trigger(aiops.DetectorScriptFailed, ""), "机器 report-vm 的脚本 tidy 失败了，退出码 1", "又跑成功了", true},
		"又跑了":      {aiops.TransitionRecoveryStarted, trigger(aiops.DetectorScriptLate, ""), "机器 report-vm 的脚本 tidy 没有按时跑", "又跑了", true},
		"让它不提醒":    {aiops.TransitionRecoveryStarted, trigger(aiops.DetectorScriptFailed, aiops.ItemOverQuiet), "机器 report-vm 的脚本 tidy 失败了，退出码 1", "有人设了不再提醒这个脚本", false},
		"机器上没有了":   {aiops.TransitionRecoveryStarted, trigger(aiops.DetectorScriptLate, aiops.ItemOverGone), "机器 report-vm 的脚本 tidy 没有按时跑", "机器上已经没有这个脚本了，或它的定时器停了", false},
		"容器停了":     {aiops.TransitionEscalated, container(""), "机器 shop-docker 的容器 shop-worker 停了，没有再起来", "01-08 04:40 UTC 停的，停之前一直开了 9 天", false},
		"容器又起来了":   {aiops.TransitionRecoveryStarted, container(""), "机器 shop-docker 的容器 shop-worker 停了，没有再起来", "又跑起来了", true},
		"容器删掉了":    {aiops.TransitionRecoveryStarted, container(aiops.ItemOverGone), "机器 shop-docker 的容器 shop-worker 停了，没有再起来", "机器上已经没有这个容器了", false},
		"盘快满了":     {aiops.TransitionEscalated, disk(""), "node-1 的盘 /data 快满了", "还剩 310 GiB（15.5%），照现在的速度约 12 天后写满", false},
		"盘更满了":     {aiops.TransitionSeverityRaised, disk(""), "node-1 的盘 /data 快满了", "还剩 310 GiB（15.5%），照现在的速度约 12 天后写满（变重了：低 → 中）", false},
		"盘腾出来了":    {aiops.TransitionRecoveryStarted, disk(""), "node-1 的盘 /data 快满了", "盘腾出地方了", true},
		"盘拔走了":     {aiops.TransitionRecoveryStarted, disk(aiops.ItemOverGone), "node-1 的盘 /data 快满了", "这块盘已经不在这台机器上了", false},
		"盘，主控重启之后": {aiops.TransitionRecoveryStarted, &aiops.DetectorTrigger{Key: aiops.DetectorDiskFilling, Target: "node-1/data"}, "node-1 的盘 /data 快满了", "盘腾出地方了", true},
		"主控重启之后":   {aiops.TransitionRecoveryStarted, &aiops.DetectorTrigger{Key: aiops.DetectorScriptFailed, Target: "report-vm/tidy.timer"}, "机器 report-vm 的脚本 tidy 失败了", "又跑成功了", true},
	} {
		a, ok := IncidentAlert(aiops.IncidentTransition{Kind: tc.kind, ToState: aiops.StateIncident, PreviousSeverity: "low", IncidentID: "i1", ClusterID: "c1", SubjectKey: "_cluster/machine_script/report-vm/tidy.timer", Severity: "medium", ReachedIncident: true, Detector: tc.detector, At: at.Add(160 * time.Minute)}, &database.NotifyPolicy{IncidentAlertsEnabled: true, NotifyResolved: true, WarningFlapThreshold: 3})
		if !ok || a.SummaryFacts == nil {
			t.Errorf("%s：没有告警", name)
			continue
		}
		c := wording.Of(wording.Chinese)
		if title := a.TitleText(c); title != tc.title {
			t.Errorf("%s：标题 %q，要 %q", name, title, tc.title)
		}
		if text := a.SummaryFacts.Text(c); text != tc.text || a.SummaryFacts.Recovers() != tc.recovers {
			t.Errorf("%s：%q 好了 = %v，要 %q %v", name, text, a.SummaryFacts.Recovers(), tc.text, tc.recovers)
		}
	}
}
