package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/machine"
)

const machineLogBody = "cannot connect to db-replica"

// machineStation 只会答 query_machine_logs
type machineStation struct {
	asked []command.QueryMachineLogsParams
}

func (s *machineStation) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	if req.Action != command.ActionQueryMachineLogs || req.Source != command.SourceAI {
		return nil, errors.New("问错了：" + req.Action)
	}
	var p command.QueryMachineLogsParams
	if err := command.ParseParams(req.Params, &p); err != nil {
		return nil, err
	}
	s.asked = append(s.asked, p)
	raw, err := json.Marshal(command.MachineLogs{Total: 1, Logs: []machine.LogEntry{{Source: "journal", Origin: "report.service", Body: machineLogBody}}, Origins: []machine.LogOrigin{{Source: "journal", Origin: "report.service", Count: 1}}})
	return &command.Result{Success: true, Output: string(raw)}, err
}

func askMachineLogs(t *testing.T, allow toolkit.PermissionCheck, params string) (string, *toolkit.Invocation, *machineStation, error) {
	t.Helper()
	station, reg, inv := &machineStation{}, toolkit.NewRegistry(), testInvocation()
	reg.Register(observeTools(Deps{Commands: station, Machines: fakeMachineReader{}, ToolTimeout: time.Second})...)
	tool, _ := reg.Lookup("query_logs")
	inv.Allow, inv.Ceiling = allow, toolkit.S1Content
	out, err := tool.Call(toolkit.WithInvocation(context.Background(), inv), "c1", allow, []byte(params))
	return out, inv, station, err
}

// 正文交给模型，存下来的那一份不带；审计记下带了哪一类
func TestQueryLogs_Machine(t *testing.T) {
	out, inv, station, err := askMachineLogs(t, allowAll, `{"machine":"backup-01","level":"ERROR","query":"db","since":"6h"}`)
	if err != nil || len(station.asked) != 1 || station.asked[0].Machine != "backup-01" || station.asked[0].Level != "error" || station.asked[0].Query != "db" {
		t.Fatalf("%v，问了 %+v", err, station.asked)
	}
	forModel, stored, ok := toolkit.SplitStored(out)
	if !ok || !strings.Contains(forModel, machineLogBody) || strings.Contains(stored, machineLogBody) || !strings.Contains(stored, "report.service") {
		t.Errorf("给模型 %s\n存下来 %s", forModel, stored)
	}
	if got := inv.Included(); len(got) != 1 || got[0] != toolkit.LabelContainerLogs {
		t.Errorf("审计记下的 %v", got)
	}
}

// 看不了 Pod 日志的人不给，也不去问 Station；没有登记的机器、与服务名一起给的同样不问
func TestQueryLogs_MachineRefused(t *testing.T) {
	noPodLogs := func(p string) bool { return p != toolkit.PermPodLogsRead }
	for name, tc := range map[string]struct {
		allow  toolkit.PermissionCheck
		params string
		want   error
	}{
		"没有权限":     {noPodLogs, `{"machine":"backup-01"}`, toolkit.ErrPermissionDenied},
		"没有这台机器":   {allowAll, `{"machine":"nobody"}`, toolkit.ErrInvalidParams},
		"与服务名一起给了": {allowAll, `{"machine":"backup-01","service":"checkout"}`, toolkit.ErrInvalidParams},
	} {
		if out, _, station, err := askMachineLogs(t, tc.allow, tc.params); !errors.Is(err, tc.want) || len(station.asked) != 0 || strings.Contains(out, machineLogBody) {
			t.Errorf("%s：%v，问了 %d 次", name, err, len(station.asked))
		}
	}
}
