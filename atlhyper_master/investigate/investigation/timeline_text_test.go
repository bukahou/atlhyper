package investigation

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 给模型的时间线：额度用完那一条写成话（哪个用途、每天 / 每月、哪一项），不给代码
func TestTimelineText_BudgetSkip(t *testing.T) {
	text := timelineText(&database.AIOpsIncidentTimeline{EventType: aiops.TimelineInvestigationSkipped,
		Detail: `{"reason":"budget","lastAt":"0001-01-01T00:00:00Z","runs":0,"afterSeconds":0,"perDay":0,"budget":{"role":"analysis","period":"daily","limit":"calls","resetsAt":"2026-12-09T00:00:00Z"}}`})
	for _, want := range []string{"额度", "没有自动做深度分析", "每天", "次数"} {
		if !strings.Contains(text, want) {
			t.Errorf("缺「%s」：%s", want, text)
		}
	}
	for _, code := range []string{"budget", "analysis", "daily", "calls", "{"} {
		if strings.Contains(text, code) {
			t.Errorf("不给代码「%s」：%s", code, text)
		}
	}
}

// 给模型的时间线写清沿用了哪一份、依据是什么
func TestTimelineText_FreshConclusion(t *testing.T) {
	detail, _ := json.Marshal(aiops.InvestigationSkip{Reason: aiops.InvestigationSkipFreshConclusion, Trigger: aiops.TriggerStateEscalated,
		LastAt: time.Date(2026, 12, 14, 3, 2, 0, 0, time.UTC), ConfidencePct: 90})
	got := timelineText(&database.AIOpsIncidentTimeline{EventType: aiops.TimelineInvestigationSkipped, Detail: string(detail)})
	for _, want := range []string{"升级", "沿用", "2026-12-14T03:02:00Z", "90%", "没有新的"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：%s", want, got)
		}
	}
}

// 给模型的时间线：调查没有完成写成话（谁点的、原因的说法、补充说明），不给错误码与 JSON
func TestTimelineText_InvestigationFailed(t *testing.T) {
	manual := timelineText(&database.AIOpsIncidentTimeline{EventType: aiops.TimelineInvestigationFailed,
		Detail: `{"role":"analysis","trigger":"manual","auto":false,"errorCode":"ai_budget_exhausted","startedAt":"2026-12-08T09:00:00Z","requestedBy":"bob","note":"看一下 DNS"}`})
	for _, want := range []string{"bob", "调查没有完成", "预算", "看一下 DNS"} {
		if !strings.Contains(manual, want) {
			t.Errorf("人点的缺「%s」：%s", want, manual)
		}
	}
	auto := timelineText(&database.AIOpsIncidentTimeline{EventType: aiops.TimelineInvestigationFailed,
		Detail: `{"role":"background","trigger":"incident_created","auto":true,"errorCode":"ai_timeout","startedAt":"2026-12-08T09:00:00Z"}`})
	if !strings.Contains(auto, "自动调查没有完成") || !strings.Contains(auto, "超时") {
		t.Errorf("自动的：%s", auto)
	}
	for _, text := range []string{manual, auto} {
		if strings.Contains(text, "ai_") || strings.Contains(text, "{") {
			t.Errorf("不给错误码与 JSON：%s", text)
		}
	}
}

// 给模型的时间线：按对象算的那一条写明是跨事件算的
func TestTimelineText_SubjectCap(t *testing.T) {
	raw, _ := json.Marshal(aiops.InvestigationSkip{Reason: aiops.InvestigationSkipDailyCap, Scope: aiops.InvestigationScopeSubject, Runs: 3, PerDay: 3})
	got := timelineText(&database.AIOpsIncidentTimeline{EventType: aiops.TimelineInvestigationSkipped, Detail: string(raw)})
	if got != "新开的这一起没有自动调查：同一对象、同一条检测 24 小时内已自动调查 3 次（跨事件算）" {
		t.Errorf("%q", got)
	}
}
