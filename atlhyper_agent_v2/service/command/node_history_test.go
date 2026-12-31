package command

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

// 写明起止的照起止，⛔ 不看同时带着的 since（那是给旧的 Station 的）；没写的到现在为止
func TestNodeHistory_Span(t *testing.T) {
	var from, to time.Time
	s := &commandService{metricsQueryRepo: &mock.MetricsQueryRepository{GetNodeMetricsHistoryFn: func(_ context.Context, _ string, a, b time.Time) (map[string][]metrics.Point, error) {
		from, to = a, b
		return nil, nil
	}}}
	ask := func(p command.QueryMetricsParams) {
		t.Helper()
		p.SubAction, p.NodeName = command.MetricsGetHistory, "node-1"
		if _, err := s.handleQueryMetrics(context.Background(), &command.Command{Params: p.ToParams()}); err != nil {
			t.Fatal(err)
		}
	}
	ask(command.QueryMetricsParams{Since: "51h", StartTime: "2030-01-01T00:00:00Z", EndTime: "2030-01-01T00:20:00Z"})
	if start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC); !from.Equal(start) || !to.Equal(start.Add(20*time.Minute)) {
		t.Errorf("写明起止：%s 到 %s", from, to)
	}
	if ask(command.QueryMetricsParams{Since: "6h"}); to.Sub(from) != 6*time.Hour || time.Since(to) > time.Minute {
		t.Errorf("最近几小时：%s 到 %s", from, to)
	}
}
