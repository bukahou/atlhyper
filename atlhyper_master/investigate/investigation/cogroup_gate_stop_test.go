package investigation

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/store/database"
)

// ctxRecordingRepo 记下读代表时收到的上下文是不是已经取消
type ctxRecordingRepo struct {
	*casefiletest.MockIncidentRepo
	canceled []bool
}

func (r *ctxRecordingRepo) GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error) {
	r.canceled = append(r.canceled, ctx.Err() != nil)
	return r.MockIncidentRepo.GetByID(ctx, id)
}

// 同一次发布的组员要不要单独调查：读代表随停机取消（停机后读库立刻放弃，不另起不受控的上下文）；
// 阳性对照：停机前读到的上下文没有取消
func TestReleaseMemberAlone_CanceledOnStop(t *testing.T) {
	repo := &ctxRecordingRepo{MockIncidentRepo: casefiletest.SandboxIncident()}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &casefiletest.HistoryReportRepo{}}, newMockAIService(""))
	e.releaseMemberAlone(triggerEvent{IncidentID: "inc-2", Severity: "warning"}, "inc-1")
	e.Stop()
	e.releaseMemberAlone(triggerEvent{IncidentID: "inc-2", Severity: "warning"}, "inc-1")
	if len(repo.canceled) != 2 || repo.canceled[0] || !repo.canceled[1] {
		t.Fatalf("停机前后读代表的上下文是否已取消：%v，want [false true]", repo.canceled)
	}
}
