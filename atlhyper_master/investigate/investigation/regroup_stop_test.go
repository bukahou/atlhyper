package investigation

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// blockingReports 读报告一直不返回，直到上下文取消；记下进来了几次、有没有等到取消
type blockingReports struct {
	*casefiletest.HistoryReportRepo
	entered  chan struct{}
	canceled chan struct{}
}

func (r *blockingReports) ListByIncident(ctx context.Context, _ string) ([]*database.AIReport, error) {
	r.entered <- struct{}{}
	select {
	case <-ctx.Done():
		close(r.canceled)
		return nil, ctx.Err()
	case <-time.After(8 * time.Second): // 兜底：没人取消时别让测试进程一直挂着
		return nil, nil
	}
}

// 组员加入后的重查还在读库时停机：读被取消，Stop 等它退出后才返回；停机之后再来的组员不再起重查
func TestRegroup_StopCancelsAndWaits(t *testing.T) {
	reports := &blockingReports{HistoryReportRepo: &casefiletest.HistoryReportRepo{}, entered: make(chan struct{}, 2), canceled: make(chan struct{})}
	e := NewEnricher(casefile.Sources{IncidentRepo: casefiletest.SandboxIncident(), ReportRepo: reports}, newMockAIService(""))
	e.bgTrigger = &backgroundTrigger{enricher: e}
	joined := aiops.IncidentCoGroupMember{ClusterID: "cluster-1", IncidentID: "inc-2", GroupID: "inc-1"}

	e.OnCoGroupMember(joined)
	<-reports.entered
	e.Stop()
	select {
	case <-reports.canceled:
	default:
		t.Error("Stop 返回时，进行中的重查应已被取消并退出")
	}

	e.OnCoGroupMember(joined)
	select {
	case <-reports.entered:
		t.Error("停机之后不再起重查")
	case <-time.After(100 * time.Millisecond):
	}
}
