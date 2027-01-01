package source

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

// 盘或内存要坏了的提醒说得出是哪台、哪块盘、型号、怎样了、该做什么；不是因为好了才结束的说明白
func TestIncidentAlert_Hardware(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	about := func(over string, facts ...aiops.HardwareFact) *aiops.DetectorTrigger {
		return &aiops.DetectorTrigger{Key: aiops.DetectorHardwareFailing, Target: "node-1", Value: len(facts), Hardware: &aiops.HardwareTrouble{Host: "node-1", Findings: facts, Over: over}}
	}
	failing := aiops.HardwareFact{Part: "disk", Name: "sda", Model: "EXAMPLE HDD", Code: "failing", Tone: "crit"}
	raid := aiops.HardwareFact{Part: "array", Name: "md0", Code: "array_missing", Tone: "crit", Value: f(1), From: f(2)}
	for name, tc := range map[string]struct {
		kind        aiops.TransitionKind
		detector    *aiops.DetectorTrigger
		title, text string
		recovers    bool
	}{
		"要坏了": {aiops.TransitionEscalated, about("", failing), "node-1：盘 sda 自己报了要坏", "型号 EXAMPLE HDD，是盘的自检结论，不是我们猜的，先备份，尽快换盘", false},
		"两样": {aiops.TransitionSeverityRaised, about("", raid, failing), "node-1：软 RAID md0 少了盘",
			"一共 2 块，少了 1 块；数据还在，先备份，再把盘补上：再坏一块就可能丢数据，另外盘 sda 自己报了要坏（变重了：低 → 中）", false},
		"好了":   {aiops.TransitionRecoveryStarted, about("", raid), "node-1：软 RAID md0 少了盘", "都回到平时的样子了", true},
		"换掉了":  {aiops.TransitionRecoveryStarted, about(aiops.ItemOverGone, failing), "node-1：盘 sda 自己报了要坏", "那块盘已经不在这台机器上了", false},
		"读不到了": {aiops.TransitionRecoveryStarted, about(aiops.ItemOverQuiet, failing), "node-1：盘 sda 自己报了要坏", "超过一天读不到它的盘，现在怎样看不到", false},
		"重启之后": {aiops.TransitionRecoveryStarted, &aiops.DetectorTrigger{Key: aiops.DetectorHardwareFailing, Target: "node-1"}, "node-1 的盘或内存要坏了", "都回到平时的样子了", true},
	} {
		a, ok := IncidentAlert(aiops.IncidentTransition{Kind: tc.kind, ToState: aiops.StateIncident, PreviousSeverity: "low", IncidentID: "i1", ClusterID: "c1", SubjectKey: "_cluster/node_hardware/node-1", Severity: "medium",
			ReachedIncident: true, Detector: tc.detector, At: time.Date(2026, 1, 8, 4, 40, 0, 0, time.UTC)}, &database.NotifyPolicy{IncidentAlertsEnabled: true, NotifyResolved: true, WarningFlapThreshold: 3})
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

// 会提醒的每一样、每一种东西，三种语言都有话说
func TestHardwareCopy_SaysEveryCode(t *testing.T) {
	for _, lang := range []wording.Language{wording.Chinese, wording.Japanese, wording.English} {
		c := wording.Of(lang).Hardware
		for _, part := range model.HealthParts() {
			if c.Items[string(part)] == "" {
				t.Errorf("%s：没有写 %s", lang, part)
			}
		}
		for _, code := range model.HealthCodes() {
			if key := string(code); code != model.HealthSectorsBad && (c.Problems[key] == "" || c.Notes[key] == "" || c.Todo[key] == "") {
				t.Errorf("%s：没有写 %s", lang, code)
			}
		}
	}
}
