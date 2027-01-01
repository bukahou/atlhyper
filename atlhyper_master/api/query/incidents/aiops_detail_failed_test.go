package incidents

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 读事件失败时：详情、链、结论的「还适不适用」都说读失败，不说成没有这起事件、也不把旧建议当成照常
func TestIncidentReadFailure_IsReported(t *testing.T) {
	broken := errors.New("disk I/O error")
	q := &AIOpsQuery{aiopsEngine: groupEngine{err: broken}}
	ctx := context.Background()
	if d, err := q.GetAIOpsIncidentDetail(ctx, "inc-1"); !errors.Is(err, broken) || d != nil {
		t.Errorf("详情：%+v %v", d, err)
	}
	if _, _, _, err := q.incidentChain(ctx, "inc-1", time.Now(), false, false); !errors.Is(err, broken) {
		t.Errorf("故障链：%v", err)
	}
	if err := q.annotateConclusion(ctx, &model.IncidentInvestigation{}, "inc-1", time.Now()); !errors.Is(err, broken) {
		t.Errorf("结论的对照：%v", err)
	}
}
