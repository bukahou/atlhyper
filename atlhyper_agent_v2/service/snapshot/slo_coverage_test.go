package snapshot

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository/ch"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/slo"
)

// 每档窗口带上查询交回的样本情况（有样本、请求数没增加的后端），主控据此分「零流量」与「没采到」
func TestFetchSLOWindow_CarriesCoverage(t *testing.T) {
	q := &mock.SLOQueryRepository{
		ListIngressSLOFn: func(context.Context, time.Duration) ([]slo.IngressSLO, error) {
			return []slo.IngressSLO{{ServiceKey: "shop/gateway", TotalRequests: 10}}, nil
		},
		IngressCoverageFn: func(time.Duration) *slo.SLOWindowCoverage {
			return &slo.SLOWindowCoverage{IdleBackends: []string{"shop/checkout"}}
		},
	}
	s := &snapshotService{
		dashboardRepo:   ch.NewDashboardRepository(&mock.MetricsQueryRepository{}, &mock.TraceQueryRepository{}, q, &mock.LogQueryRepository{}, nil),
		sloWindowCaches: map[string]*sloWindowCache{},
	}
	data := s.fetchSLOWindow(context.Background(), sloWindow("1h", time.Minute))
	if data == nil || data.Coverage == nil || !slices.Equal(data.Coverage.IdleBackends, []string{"shop/checkout"}) {
		t.Fatalf("窗口数据：%+v", data)
	}
}
