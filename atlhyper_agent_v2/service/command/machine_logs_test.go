package command

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/machine"
)

type fakeMachineLogs struct {
	asked []command.QueryMachineLogsParams
}

func (f *fakeMachineLogs) QueryMachineLogs(_ context.Context, p command.QueryMachineLogsParams) (*command.MachineLogs, error) {
	f.asked = append(f.asked, p)
	return &command.MachineLogs{Total: 1, Logs: []machine.LogEntry{{Body: "done"}}}, nil
}

func TestExecute_QueryMachineLogs(t *testing.T) {
	repo := &fakeMachineLogs{}
	svc := newTestService(nil, nil, &mock.MetricsQueryRepository{})
	WithMachineLogsQuery(repo)(svc)
	run := func(p command.QueryMachineLogsParams) *command.Result {
		return svc.Execute(context.Background(), &command.Command{ID: "c", Action: command.ActionQueryMachineLogs, Source: command.SourceWeb, Params: p.ToParams()})
	}
	if r := run(command.QueryMachineLogsParams{Machine: "backup-01", TimeWindow: command.TimeWindow{Since: "1h"}, Level: "error"}); !r.Success || len(repo.asked) != 1 || repo.asked[0].Level != "error" {
		t.Errorf("%+v，问了 %+v", r, repo.asked)
	}
	// 参数不对的不去查
	if r := run(command.QueryMachineLogsParams{Machine: "../etc", TimeWindow: command.TimeWindow{Since: "1h"}}); r.Success || len(repo.asked) != 1 {
		t.Errorf("名字不像样也去查了：%+v", r)
	}
	svc.machineLogs = nil
	if r := run(command.QueryMachineLogsParams{Machine: "backup-01"}); r.Success || r.Code != command.CodeNotConfigured {
		t.Errorf("没有配存储：%+v", r)
	}
}
