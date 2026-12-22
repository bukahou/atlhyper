package command

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/querytrack"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// trackedTraces 查询时像 ClickHouse 客户端那样记一条用时
type trackedTraces struct {
	repository.TraceQueryRepository
}

func (trackedTraces) ListServices(ctx context.Context, _ time.Duration, _, _ string) ([]apm.APMService, error) {
	querytrack.From(ctx).Add(time.Now(), command.QueryTiming{Operation: "SELECT", Table: "otel_traces", Wait: time.Second})
	return nil, nil
}

// 指令里发的查询带着「有人在等」的标记，用时随结果交回；用时只给链路用，不进历史
func TestExecute_ReturnsQueryTimings(t *testing.T) {
	svc := NewCommandService("c1", nil, nil, trackedTraces{}, nil, nil, nil, nil)
	res := svc.Execute(context.Background(), &command.Command{ID: "q1", Action: command.ActionQueryTraces, Source: command.SourceWeb,
		Params: command.QueryTracesParams{SubAction: command.TraceListServices}.ToParams()})
	if !res.Success || res.Timing == nil || len(res.Timing.Queries) != 1 || res.Timing.Queries[0].Wait != time.Second {
		t.Fatalf("应带上一条查询的用时：%+v %+v", res, res.Timing)
	}
	if meta := res.Metadata(); meta.Timing != nil {
		t.Errorf("存进历史的结论里不应有用时：%+v", meta.Timing)
	}
	// 没发查询的不带
	if res := svc.Execute(context.Background(), &command.Command{ID: "x", Action: command.ActionQueryLogs, Source: command.SourceWeb}); res.Timing != nil {
		t.Errorf("没发查询：%+v", res.Timing)
	}
}
