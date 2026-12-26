package command

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/log"
)

// 指令里写了只要应用日志：列表与柱图都照做；没写（旧版 Master）与写了都要时两类都给；写法不认识的拒绝执行
func TestQueryLogs_KindReachesTheQuery(t *testing.T) {
	for _, sub := range []string{command.LogsList, command.LogsHistogram} {
		for kind, want := range map[string]bool{command.LogKindApp: true, command.LogKindAll: false, "": false} {
			var got *bool
			repo := &mock.LogQueryRepository{
				QueryLogsFn: func(_ context.Context, o repository.LogQueryOptions) (*log.QueryResult, error) {
					got = &o.AppOnly
					return &log.QueryResult{}, nil
				},
				QueryHistogramFn: func(_ context.Context, o repository.LogQueryOptions) (*log.HistogramResult, error) {
					got = &o.AppOnly
					return &log.HistogramResult{}, nil
				},
			}
			res := newTestService(nil, repo, nil).Execute(context.Background(), &command.Command{ID: "q", Action: command.ActionQueryLogs, Source: command.SourceWeb,
				Params: command.QueryLogsParams{SubAction: sub, Kind: kind}.ToParams()})
			if !res.Success || got == nil || *got != want {
				t.Errorf("sub_action=%q kind=%q：只要应用日志 = %v，want %v（%s）", sub, kind, got, want, res.Error)
			}
		}
	}
	res := newTestService(nil, &mock.LogQueryRepository{}, nil).Execute(context.Background(), &command.Command{ID: "q", Action: command.ActionQueryLogs, Source: command.SourceWeb,
		Params: map[string]any{"kind": "contianer"}})
	if res.Success || res.Code != command.CodeInvalidParams {
		t.Errorf("不认识的写法要拒绝，⛔ 当成都要：%+v", res)
	}
}
