package alert

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/wording"
)

// 落库再读回，哪种语言写出来都不变；没有结构化内容的照原文；存坏了的当没有
func TestSummaryFacts_StoredAndReadBack(t *testing.T) {
	at := time.Date(2026, 12, 24, 3, 30, 0, 0, time.UTC)
	now, left := 480.0, 1
	for _, facts := range []SummaryFacts{
		{Code: SummaryEscalated, At: at, Serving: &aiops.WorkloadReplicas{Desired: 3, Available: 0}, ServingWas: &left, Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency, Reason: aiops.ReasonAboveUsual,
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

// 出事时没告诉人、后来变重才第一次说：说出了什么事，不说变重；告诉过的写上从哪一档变成哪一档、刚才还剩几个。别的句子不动
func TestSinceTold(t *testing.T) {
	crash := &aiops.IncidentProblem{Signal: "container_crash", Reason: "CrashLoopBackOff"}
	var before, worse, cleared Alert
	before.Say(SummaryFacts{Code: SummaryEscalated, Problem: crash, Serving: &aiops.WorkloadReplicas{Desired: 2, Available: 1}})
	raised := SummaryFacts{Code: SummarySeverityRaised, From: SeverityHigh, Severity: SeverityCritical, Problem: crash, Serving: &aiops.WorkloadReplicas{Desired: 2}}
	worse.Say(raised)
	worse.SinceTold(before, false)
	if want := "容器反复被终止，2 个副本全断了，现在接不了请求"; worse.Summary != want {
		t.Errorf("没告诉过人的：%s", worse.Summary)
	}
	worse.Say(raised)
	worse.SinceTold(before, true)
	if want := "容器反复被终止，2 个副本全断了，现在接不了请求，刚才还剩 1 个（变重了：高 → 严重）"; worse.Summary != want {
		t.Errorf("告诉过的：%s", worse.Summary)
	}
	cleared.Say(SummaryFacts{Code: SummaryRiskCleared})
	want := cleared.Summary
	if cleared.SinceTold(before, true); want == "" || cleared.Summary != want {
		t.Errorf("恢复那一句不该换: %s", cleared.Summary)
	}
}

// 重复提醒：已经多久按发的那一刻写，几个数写明是什么时候的；刚说的不加；发布卡住的同一个写法；已结束的不动
func TestAsOf(t *testing.T) {
	at, now := time.Date(2026, 12, 24, 3, 37, 0, 0, time.UTC), 480.0
	worse := Alert{Status: StatusFiring}
	worse.Say(SummaryFacts{Code: SummaryEscalated, At: at, Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency, Reason: aiops.ReasonAboveUsual,
		Usual: &aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: &now, SameTime: &now, Days: 7, Since: at.Add(-7 * time.Minute)}}})
	stuck := Alert{Status: StatusFiring}
	stuck.Say(SummaryFacts{Code: SummaryReoccurring, Count: 2, Inner: &SummaryFacts{Code: SummaryEscalated, At: at, Problem: &aiops.IncidentProblem{Signal: aiops.SignalRolloutStuck,
		Rollout: &aiops.StuckRollout{Since: at.Add(-10 * time.Minute), Desired: 2}}}})
	for _, lang := range wording.Languages() {
		c := wording.Of(lang)
		for name, a := range map[string]Alert{"变差": worse, "发布卡住": stuck} {
			first := a.SummaryText(c)
			soon, later := a.AsOf(at.Add(5*time.Minute)), a.AsOf(at.Add(20*time.Hour))
			if got := soon.SummaryText(c); got != first {
				t.Errorf("%s·%s 刚说的不变：%s", name, lang, got)
			}
			if got := later.SummaryText(c); !strings.Contains(got, "20") || !strings.Contains(got, "12-24 03:37") || got == first {
				t.Errorf("%s·%s 二十小时后：%s", name, lang, got)
			}
			if a.SummaryText(c) != first {
				t.Errorf("%s·%s 原来的不该改", name, lang)
			}
		}
	}
	worse.Status = StatusResolved
	if got := worse.AsOf(at.Add(20 * time.Hour)); got.SummaryText(wording.Of(wording.Default)) != worse.SummaryText(wording.Of(wording.Default)) {
		t.Error("已结束的不动")
	}
}

// 句子里的时刻按说出去的那个时区写：与同一条消息里的「开始时间」一致；存下的原文按 UTC
func TestAsOf_TimesInReadersZone(t *testing.T) {
	at := time.Date(2026, 1, 5, 18, 30, 0, 0, time.UTC)
	tokyo := time.FixedZone("JST", 9*3600)
	killed := Alert{Status: StatusFiring}
	killed.Say(SummaryFacts{Code: SummaryMemoryKill, MemoryKill: &aiops.MemoryKill{Container: "app", Limit: "512Mi", At: at.In(time.FixedZone("CST", 8*3600)), Pods: 1}})
	if !strings.Contains(killed.Summary, "01-05 18:30 UTC") {
		t.Errorf("存下的原文：%s", killed.Summary)
	}
	for _, status := range []Status{StatusFiring, StatusResolved} {
		killed.Status = status
		for _, lang := range wording.Languages() {
			c := wording.Of(lang)
			said := killed.AsOf(at.Add(time.Minute).In(tokyo))
			if got := said.SummaryText(c); !strings.Contains(got, "01-06 03:30 JST") || strings.Contains(got, "UTC") {
				t.Errorf("%s %s：%s", status, lang, got)
			}
		}
	}
}

// 变重的那一刻容器刚因为内存撑满被终止：问题还只记成「重启了」时，也写内存到了上限
func TestSummaryFacts_RaisedByMemoryKill(t *testing.T) {
	f := &SummaryFacts{Code: SummarySeverityRaised, Severity: SeverityHigh, From: SeverityMedium,
		Problem:    &aiops.IncidentProblem{Signal: aiops.SignalRestarts},
		MemoryKill: &aiops.MemoryKill{Pod: "checkout-1", Container: "app", Limit: "512Mi", At: time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC), Back: true}}
	if text := f.Text(wording.Of("zh")); !strings.Contains(text, "容器 app 内存到了上限 512Mi") {
		t.Errorf("没写内存到了上限：%s", text)
	}
}

// 要 0 个副本的工作负载：不说「要的副本断了」，也不说它自己没有异常（页面那边说，见 aiops.WhatOf）
func TestNow_WantsNoReplicas(t *testing.T) {
	for _, p := range []*aiops.IncidentProblem{nil, {Signal: aiops.SignalWorkloadUnavailable, Reason: "100"}} {
		f := &SummaryFacts{Problem: p, Serving: &aiops.WorkloadReplicas{}}
		if got := f.now(wording.Of(wording.Chinese)); got != "" {
			t.Errorf("问题 %+v：写了 %q", p, got)
		}
	}
}
