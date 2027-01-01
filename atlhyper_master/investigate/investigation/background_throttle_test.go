package investigation

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// throttleSummary 模型按结构交的一份初步看法
const throttleSummary = `{"verdict":"likely","likely":"内存上限不够用","basis":["上次退出是内存超限"],"missing":"没看堆"}`

// 同一起事件刚做完后台分析（冷却时间内，例如人刚点过）又自动触发：错误码是自己的（不是调用模型失败），
// 不调模型、不记「自动调查没有完成」，重启后不算已定（接着定时照常查）
func TestAutoInvestigation_CooldownNotRecorded(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	ctx := context.Background()
	casefiletest.CreateBudgetIncident(t, db, "inc-cd")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	// 只看后台分析这一段：深度分析设成手动（冷却挡下后照常判断要不要带出深度分析，见下一条）
	putBudget(t, db, &database.AIRoleBudget{Role: "analysis", AutoTriggerMinSeverity: "high", AutoTriggerMode: "manual"})
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)

	e.recordCall("inc-cd") // 同一起的后台分析刚做完
	if _, err := e.SummarizeBackground(ctx, "inc-cd", aiops.TriggerIncidentCreated); ai.ErrorCode(err) != ai.CodeCooldown {
		t.Fatalf("冷却挡下的错误码应是 %s：%v（%s）", ai.CodeCooldown, err, ai.ErrorCode(err))
	}

	budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-cd", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if svc.callCount.Load() != 0 {
		t.Fatalf("冷却时间内不调模型（调了 %d 次）", svc.callCount.Load())
	}
	if n := len(failuresOf(t, db, "inc-cd")); n != 0 {
		t.Errorf("冷却挡下的不记没查完（%d 条）", n)
	}
	if decided, err := e.autoDecided(ctx, "inc-cd"); err != nil || decided {
		t.Errorf("冷却挡下的不算自动调查已定：%v %v", decided, err)
	}

	again := newMockAIService(throttleSummary)
	restartWith(t, db, again)
	if again.callCount.Load() != 1 || autoReportsOf(t, db, "inc-cd") != 1 {
		t.Errorf("重启后接着定时照常查一次（调了 %d 次）", again.callCount.Load())
	}
}

// fillBackgroundSlots 占满后台分析的空位；返回放掉一个空位的函数
func fillBackgroundSlots(e *Enricher) func() {
	for range maxConcurrentAnalysis {
		e.concurrencySem <- struct{}{}
	}
	return func() { <-e.concurrencySem }
}

// 同时进行的后台分析已满：等空位再查（不是直接放弃）；空出来之后这一次照常做完、存下自动调查的报告
func TestBackgroundBusy_WaitsForSlot(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-busy")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	// 只看后台分析：深度分析设成手动，不随后自动带出（否则它在自己的协程里跑到测试结束之后）
	putBudget(t, db, &database.AIRoleBudget{Role: "analysis", AutoTriggerMinSeverity: "high", AutoTriggerMode: "manual"})
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	release := fillBackgroundSlots(e)

	done := make(chan struct{})
	go func() {
		budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-busy", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
		close(done)
	}()
	time.Sleep(100 * time.Millisecond)
	release()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("空出位子后应接着做完")
	}
	if svc.callCount.Load() != 1 || autoReportsOf(t, db, "inc-busy") != 1 {
		t.Errorf("等到空位后照常查一次（调了 %d 次）", svc.callCount.Load())
	}
	if n := len(failuresOf(t, db, "inc-busy")); n != 0 {
		t.Errorf("等到了就不记没查完（%d 条）", n)
	}
	if _, started := e.AnalysisStatus("inc-busy"); started {
		t.Error("深度分析设成手动，不应自动带出")
	}
}

// 等空位等到了时限：错误码是自己的（不是调用模型失败），不调模型、不记没查完，重启后不算已定
func TestBackgroundBusy_TimeoutNotRecorded(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	ctx := context.Background()
	casefiletest.CreateBudgetIncident(t, db, "inc-full")
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	release := fillBackgroundSlots(e)
	defer release()

	waitCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	startedAt := time.Now()
	_, err := e.SummarizeBackground(waitCtx, "inc-full", aiops.TriggerIncidentCreated)
	if ai.ErrorCode(err) != ai.CodeBackgroundBusy {
		t.Fatalf("没等到空位的错误码应是 %s：%v（%s）", ai.CodeBackgroundBusy, err, ai.ErrorCode(err))
	}
	if svc.callCount.Load() != 0 {
		t.Errorf("没等到空位不调模型（调了 %d 次）", svc.callCount.Load())
	}
	e.recordFailure("inc-full", failureOf("background", aiops.TriggerIncidentCreated, "", "", startedAt, err), err)
	if n := len(failuresOf(t, db, "inc-full")); n != 0 {
		t.Errorf("没等到空位的不记没查完（%d 条）", n)
	}
	if decided, err := e.autoDecided(ctx, "inc-full"); err != nil || decided {
		t.Errorf("没等到空位的不算自动调查已定：%v %v", decided, err)
	}
}

// 冷却挡下（摘要刚由别的一次做完）当作摘要刚做完：照常按严重度判断要不要带出自动深度分析（额度、模式的规则不变）；
// 严重度不够时不带。时间线上不出现新条目
func TestAutoInvestigation_CooldownStillLeadsToDeepAnalysis(t *testing.T) {
	for _, c := range []struct {
		name, severity string
		want           bool
	}{
		{"严重度够", "high", true},
		{"严重度不够", "medium", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			db := casefiletest.OpenResumeDB(t)
			casefiletest.CreateBudgetIncident(t, db, "inc-cd2")
			putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
			putBudget(t, db, &database.AIRoleBudget{Role: "analysis", AutoTriggerMinSeverity: "high", AutoTriggerMode: "auto"})
			svc := failingAnalyzeService{mockAIService: newMockAIService(throttleSummary), err: errors.New("桩：深度分析不真的跑")}
			e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)

			e.recordCall("inc-cd2") // 同一起的后台分析刚做完（例如人刚点过）
			budgetTrigger(e, db).processSync(triggerEvent{IncidentID: "inc-cd2", Severity: c.severity, Trigger: aiops.TriggerStateEscalated})
			if svc.callCount.Load() != 0 {
				t.Fatalf("冷却时间内不调后台模型（调了 %d 次）", svc.callCount.Load())
			}
			job, started := e.AnalysisStatus("inc-cd2")
			if started != c.want {
				t.Fatalf("带没带出深度分析：%v，应为 %v", started, c.want)
			}
			if started {
				if job.RequestedBy != "" {
					t.Errorf("带出的是自动深度分析（没有发起人）：%+v", job)
				}
				waitAnalysisDone(t, e, "inc-cd2")
			}
		})
	}
}
