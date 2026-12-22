package enricher

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

func failuresOf(t *testing.T, db *database.DB, id string) []aiops.InvestigationFailedDetail {
	t.Helper()
	rows, err := db.AIOpsIncident.GetTimeline(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []aiops.InvestigationFailedDetail
	for _, row := range rows {
		if row.EventType != aiops.TimelineInvestigationFailed {
			continue
		}
		var d aiops.InvestigationFailedDetail
		if err := json.Unmarshal([]byte(row.Detail), &d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

// 自动调查（后台分析）调模型失败：时间线记一条（自动、错误码、开始时刻）；主控重启后不再自动重试它
func TestAutoInvestigationFailure_RecordedAndNotRetriedAfterRestart(t *testing.T) {
	db := openResumeDB(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-60 * time.Second).Truncate(time.Second)
	inc := &database.AIOpsIncident{ID: "inc-x", ClusterID: "cluster-1", State: "warning", Severity: "high", Subject: "shop/deployment/web",
		Source: database.IncidentSourceCondition, ConditionID: "cond-1", StartedAt: at, CreatedAt: at}
	if err := db.AIOpsIncident.CreateIncident(ctx, inc); err != nil {
		t.Fatal(err)
	}

	svc := newMockAIServiceErr(fmt.Errorf("调模型: %w", context.DeadlineExceeded))
	e := NewEnricher(db.AIOpsIncident, db.AIReport, svc)
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}
	bt.processSync(triggerEvent{IncidentID: "inc-x", Severity: "high", Trigger: TriggerIncidentCreated})
	if svc.callCount.Load() != 1 {
		t.Fatalf("应调一次模型（%d 次）", svc.callCount.Load())
	}
	rows := failuresOf(t, db, "inc-x")
	if len(rows) != 1 {
		t.Fatalf("应记一条 investigation_failed：%+v", rows)
	}
	if d := rows[0]; !d.Auto || d.RequestedBy != "" || d.ErrorCode != ai.CodeTimeout || d.Trigger != TriggerIncidentCreated ||
		d.Role != aiops.InvestigationRoleBackground || d.StartedAt.IsZero() {
		t.Fatalf("那一条：%+v", d)
	}

	again := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	restartWith(t, db, again)
	if again.callCount.Load() != 0 {
		t.Errorf("已记过失败的那一次，重启后不自动重试（调了 %d 次）", again.callCount.Load())
	}
	if n := len(failuresOf(t, db, "inc-x")); n != 1 {
		t.Errorf("不重复记（%d 条）", n)
	}
}

// AI 没配（后台分析的角色没分配提供商）是配置状态，不记；重启后照上一批的规则再定一次（不花钱）
func TestAutoInvestigation_UnconfiguredNotRecorded(t *testing.T) {
	db := openResumeDB(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-60 * time.Second).Truncate(time.Second)
	if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: "inc-y", ClusterID: "cluster-1", State: "warning", Severity: "high",
		Subject: "shop/deployment/api", Source: database.IncidentSourceCondition, ConditionID: "cond-2", StartedAt: at, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	e := NewEnricher(db.AIOpsIncident, db.AIReport, newMockAIServiceErr(ai.ErrRoleNotAssigned))
	(&backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}).processSync(triggerEvent{IncidentID: "inc-y", Severity: "high", Trigger: TriggerIncidentCreated})
	if n := len(failuresOf(t, db, "inc-y")); n != 0 {
		t.Fatalf("AI 没配不记（%d 条）", n)
	}
	again := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	restartWith(t, db, again)
	if again.callCount.Load() != 1 {
		t.Errorf("没记过的照旧再定一次（调了 %d 次）", again.callCount.Load())
	}
}

// failingAnalyzeService 深度分析一律失败
type failingAnalyzeService struct {
	*mockAIService
	err error
}

func (f failingAnalyzeService) Analyze(context.Context, *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	return nil, f.err
}

// 自动带出的深度分析没查完：同样记一条（自动、深度分析）；人点的不算自动调查已定
func TestAutoDeepAnalysisFailure_Recorded(t *testing.T) {
	db := openResumeDB(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-60 * time.Second).Truncate(time.Second)
	if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: "inc-z", ClusterID: "cluster-1", State: "incident", Severity: "high",
		Subject: "shop/deployment/web", Source: database.IncidentSourceCondition, ConditionID: "cond-3", StartedAt: at, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	e := NewEnricher(db.AIOpsIncident, db.AIReport, failingAnalyzeService{mockAIService: newMockAIService(`{}`), err: fmt.Errorf("x: %w", ai.ErrBudgetExhausted)})
	for _, req := range []AnalysisRequest{
		{IncidentID: "inc-z", Trigger: TriggerManual, RequestedBy: "bob", Note: "看一下"},
		{IncidentID: "inc-z", Trigger: TriggerAutoEscalation},
	} {
		if !e.TriggerAnalysis(req) {
			t.Fatal("应启动")
		}
		waitAnalysisDone(t, e, "inc-z")
		decided, err := e.autoDecided(ctx, "inc-z")
		if err != nil {
			t.Fatal(err)
		}
		if want := req.Trigger != TriggerManual; decided != want {
			t.Errorf("%s 失败后自动调查算不算已定：%v，应为 %v", req.Trigger, decided, want)
		}
	}
	rows := failuresOf(t, db, "inc-z")
	if len(rows) != 2 || rows[0].Auto || rows[0].RequestedBy != "bob" || rows[0].Note != "看一下" ||
		!rows[1].Auto || rows[1].Trigger != TriggerAutoEscalation || rows[1].Role != aiops.InvestigationRoleAnalysis || rows[1].ErrorCode != ai.CodeBudgetExhausted {
		t.Fatalf("各记一条：%+v", rows)
	}
}

func waitAnalysisDone(t *testing.T, e *Enricher, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if job, ok := e.AnalysisStatus(id); ok && job.State != JobRunning {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("深度分析没在 5 秒内结束")
		}
		time.Sleep(10 * time.Millisecond)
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
