package alert

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/wording"
)

// 落库再读回，哪种语言写出来都不变；没有结构化内容的照原文；存坏了的当没有
func TestSummaryFacts_StoredAndReadBack(t *testing.T) {
	at := time.Date(2026, 12, 24, 3, 30, 0, 0, time.UTC)
	now, peak := 480.0, 87
	for _, facts := range []SummaryFacts{
		{Code: SummaryEscalated, PeakRisk: &peak, At: at, Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency, Reason: aiops.ReasonAboveUsual,
			Usual: &aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: &now, SameTime: &now, Days: 7, Since: at.Add(-time.Hour)}}},
		{Code: SummaryMemoryKill, MemoryKill: &aiops.MemoryKill{Container: "app", Limit: "512Mi", At: at, Pods: 2}},
		{Code: SummaryReoccurring, Count: 3, Inner: &SummaryFacts{Code: SummaryCondition, Condition: &aiops.ConditionTrigger{Name: "checkout errors", Op: aiops.ConditionOpBelow, Unit: "rps", Value: 1, Threshold: 2}}},
	} {
		back := ParseSummaryFacts(facts.JSON())
		if back == nil || !reflect.DeepEqual(*back, facts) {
			t.Fatalf("%s 读回来不一样：%+v", facts.Code, back)
		}
		for _, lang := range wording.Languages() {
			if text := back.Text(wording.Of(lang)); text == "" || text != facts.Text(wording.Of(lang)) {
				t.Errorf("%s · %s：%q", facts.Code, lang, text)
			}
		}
	}
	old := Alert{Summary: "以前写好的原文"}
	if got := old.SummaryText(wording.Of(wording.English)); got != old.Summary {
		t.Errorf("没有结构化内容的照原文：%q", got)
	}
	for _, broken := range []string{"", "{", "{}"} {
		if ParseSummaryFacts(broken) != nil {
			t.Errorf("%q 当成了有内容", broken)
		}
	}
}

// 出事时没告诉人、后来变重才第一次说：说出了什么事、现在的峰值风险；别的句子不动
func TestSayProblemOf(t *testing.T) {
	low, high := 72, 93
	var before, raised, cleared Alert
	before.Say(SummaryFacts{Code: SummaryEscalated, PeakRisk: &low, Problem: &aiops.IncidentProblem{Signal: "container_crash", Reason: "OOMKilled"}})
	raised.Say(SummaryFacts{Code: SummarySeverityRaised, Severity: SeverityCritical, PeakRisk: &high})
	raised.SayProblemOf(before)
	if !strings.Contains(raised.Summary, "内存超限") || !strings.Contains(raised.Summary, "93") || *before.SummaryFacts.PeakRisk != low {
		t.Errorf("要说出了什么事与现在的峰值: %s", raised.Summary)
	}
	cleared.Say(SummaryFacts{Code: SummaryRiskCleared})
	if want := cleared.Summary; want == "" {
		t.Fatal("没写成句子")
	} else if cleared.SayProblemOf(before); cleared.Summary != want {
		t.Errorf("恢复那一句不该换: %s", cleared.Summary)
	}
}
