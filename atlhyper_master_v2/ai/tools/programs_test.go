package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

type fakeMachines struct{ platform string }

func (fakeMachines) ListMachines(context.Context, string) (*model.MachineList, error) {
	return &model.MachineList{Machines: []model.MachineView{{ID: "m1", Name: "nas"}}}, nil
}

func (f fakeMachines) GetMachine(context.Context, string) (*model.MachineDetail, error) {
	node := &model.NodeMetricsView{}
	node.Platform = f.platform
	return &model.MachineDetail{Machine: model.MachineView{Name: "nas"}, Node: node}, nil
}

type programsRunner struct {
	usage metrics.ProgramUsage
	asked map[string]any
}

func (r *programsRunner) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	r.asked = req.Params
	raw, err := json.Marshal(r.usage)
	return &command.Result{Success: true, Output: string(raw)}, err
}

func TestQueryPrograms(t *testing.T) {
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	runner := &programsRunner{usage: metrics.ProgramUsage{Reported: true, Alive: true, Lists: []metrics.ProgramList{{Resource: metrics.ProgramCPU, StepSeconds: 30, Times: []time.Time{at, at.Add(30 * time.Second)}, Total: []float64{20, 80},
		Rows: []metrics.ProgramRow{{Kind: metrics.ProgramTimer, Unit: "cron", Program: "backup.py", Values: []float64{0, 70}}, {Kind: metrics.ProgramService, Unit: "shop", Values: []float64{12, 6}}}}}}}
	window := command.TimeWindow{StartTime: "2030-01-01T00:00:00Z", EndTime: "2030-01-01T00:10:00Z"}
	ask := func(name, platform string) string {
		t.Helper()
		got, err := queryPrograms(toolkit.WithInvocation(context.Background(), testInvocation()), Deps{Commands: runner, Machines: fakeMachines{platform}}, "c1", name, window)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := ask("node-1", "")
	for _, want := range []string{`"state":"ok"`, `"name":"backup.py","inside":"cron","average":35,"peak":70,"sharePct":70`, `"highest":{"at":"2030-01-01T00:00:30Z","total":80,"top":[{"kind":"timer","name":"backup.py","inside":"cron","amount":70}`} {
		if !strings.Contains(got, want) {
			t.Errorf("没有 %s：%s", want, got)
		}
	}
	if strings.Contains(got, "points") || runner.asked["node_name"] != "node-1" {
		t.Errorf("%v %s", runner.asked, got)
	}
	if ask("nas", "linux"); runner.asked["node_name"] != machine.HostID("nas") {
		t.Errorf("登记过的机器问的是 %v", runner.asked["node_name"])
	}
	runner.asked = nil
	if got := ask("nas", machine.SystemMac); !strings.Contains(got, `"state":"not_on_mac"`) || runner.asked != nil {
		t.Errorf("Mac：%s", got)
	}
	runner.usage = metrics.ProgramUsage{Alive: true}
	if got := ask("node-1", ""); !strings.Contains(got, `"state":"agent_old"`) {
		t.Errorf("旧的 Agent：%s", got)
	}
}
