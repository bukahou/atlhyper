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

// 缓存多久：数据满窗口的照旧；刚装好、数据还少的按已有的多少缩短，一个样本都没有的隔 5 分钟再查；不知道有多久的照旧
func TestSLOWindow_FreshFor(t *testing.T) {
	week := sloWindow("7d", time.Hour)
	end := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	data := func(span time.Duration) *slo.SLOWindowData {
		first := end.Add(-span)
		return &slo.SLOWindowData{Current: []slo.IngressSLO{{ServiceKey: "shop/checkout", TotalRequests: 3}},
			Coverage: &slo.SLOWindowCoverage{IdleBackends: []string{}, FirstAt: &first, LastAt: &end}}
	}
	unknown := data(time.Minute)
	unknown.Coverage.FirstAt = nil
	for _, c := range []struct {
		name string
		data *slo.SLOWindowData
		want time.Duration
	}{
		{"满 7 天", data(7 * 24 * time.Hour), time.Hour}, {"10 小时以上", data(11 * time.Hour), time.Hour},
		{"半小时", data(30 * time.Minute), 3 * time.Minute}, {"1 分钟", data(time.Minute), time.Minute},
		{"一个样本都没有", &slo.SLOWindowData{Coverage: &slo.SLOWindowCoverage{IdleBackends: []string{}}}, 5 * time.Minute},
		{"不知道有多久", unknown, time.Hour}, {"没带样本情况", &slo.SLOWindowData{}, time.Hour},
	} {
		if got := week.freshFor(c.data); got != c.want {
			t.Errorf("%s：%v，应为 %v", c.name, got, c.want)
		}
	}
	if got := sloWindow("1h", time.Minute).freshFor(data(30 * time.Minute)); got != time.Minute {
		t.Errorf("短窗口不加长：%v", got)
	}
}
