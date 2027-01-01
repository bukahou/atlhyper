package investigation

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 停止之后再来的调查（事件变化、延时重投）不再入队
func TestBackgroundTrigger_SubmitAfterStopRejected(t *testing.T) {
	bt := &backgroundTrigger{queue: make(chan triggerEvent, 1)}
	bt.Stop()
	bt.Stop() // 重复停止不出错
	err := bt.Submit(triggerEvent{IncidentID: "inc-1", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	if n := len(bt.queue); n != 0 || !errors.Is(err, errTriggerStopped) {
		t.Fatalf("停止后不应再入队：队列里有 %d 个，%v", n, err)
	}
}

// 对照：没停止时照常入队
func TestBackgroundTrigger_SubmitWhileRunningAccepted(t *testing.T) {
	bt := &backgroundTrigger{queue: make(chan triggerEvent, 1)}
	if err := bt.Submit(triggerEvent{IncidentID: "inc-1", Severity: "high", Trigger: aiops.TriggerIncidentCreated}); err != nil || len(bt.queue) != 1 {
		t.Fatalf("运行中照常入队：队列里有 %d 个，%v", len(bt.queue), err)
	}
}

// blockingBudgets 读预算时卡住，直到读的上下文结束（或测试放行）；entered 在第一次进入读取时关闭
type blockingBudgets struct {
	database.AIRoleBudgetRepository
	entered  chan struct{}
	returned chan error
	release  chan struct{}
}

func (b *blockingBudgets) Get(ctx context.Context, _ string) (*database.AIRoleBudget, error) {
	select {
	case <-b.entered:
	default:
		close(b.entered)
	}
	var err error
	select {
	case <-ctx.Done():
		err = ctx.Err()
	case <-b.release:
	}
	b.returned <- err
	return nil, err
}

// 停机时正在读预算的那一次调查：读取随停止取消、及时返回，不等到读完
func TestBackgroundTrigger_StopCancelsInFlightBudgetRead(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-s")
	budgets := &blockingBudgets{entered: make(chan struct{}), returned: make(chan error, 4), release: make(chan struct{})}
	t.Cleanup(func() { close(budgets.release) })
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, newMockAIService(throttleSummary))
	bt := newBackgroundTrigger(e, budgets, time.UTC)

	bt.Submit(triggerEvent{IncidentID: "inc-s", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
	select {
	case <-budgets.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("这次调查没有走到读预算")
	}
	bt.Stop()
	select {
	case err := <-budgets.returned:
		if err == nil {
			t.Errorf("读取应因停止而取消")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("停止后正在进行的预算读取没有随之取消（读取的上下文不随停止结束）")
	}
}
