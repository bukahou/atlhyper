package observe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

type listedMachine struct{ detail *model.MachineDetail }

func (o listedMachine) GetMachine(context.Context, string) (*model.MachineDetail, error) {
	return o.detail, nil
}

// refusing 旧的 Station：不认得这种查询
type refusing struct{ genaiOps }

func (refusing) ExecuteCommandSync(context.Context, *model.CreateCommandRequest, time.Duration) (*command.Result, error) {
	return &command.Result{Error: "未知的指标查询 sub_action", Code: command.CodeInvalidParams}, nil
}

func usageFixture() metrics.ProgramUsage {
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	return metrics.ProgramUsage{Reported: true, Alive: true, Lists: []metrics.ProgramList{{Resource: metrics.ProgramCPU, StepSeconds: 30, Times: []time.Time{at, at.Add(30 * time.Second)}, Total: []float64{50, 20},
		Rows: []metrics.ProgramRow{
			{Kind: metrics.ProgramTimer, Unit: "cron", Program: "backup.py", Values: []float64{30, 0}},
			{Kind: metrics.ProgramService, Unit: "shop", Values: []float64{5, 21}},
			{Kind: metrics.ProgramContainer, Container: "shop-web", Values: []float64{5, 0}},
			{Kind: metrics.ProgramPods, Values: []float64{0, 0}},
		}}}}
}

func TestMachinePrograms(t *testing.T) {
	answer := func(u metrics.ProgramUsage) ObserveOps {
		return &genaiOps{out: map[string]any{command.MetricsProgramUsage: u}}
	}
	for name, c := range map[string]struct {
		query string
		ops   ObserveOps
		code  int
		state model.ProgramsState
	}{
		"有":            {"cluster_id=c1", answer(usageFixture()), 200, model.ProgramsOK},
		"写明从什么时候到什么时候": {"cluster_id=c1&start=2030-01-01T00:00:00Z&end=2030-01-01T00:10:00Z", answer(usageFixture()), 200, model.ProgramsOK},
		"Agent 还不会报":   {"cluster_id=c1", answer(metrics.ProgramUsage{Alive: true}), 200, model.ProgramsAgentOld},
		"什么都没有收到":      {"cluster_id=c1", answer(metrics.ProgramUsage{}), 200, model.ProgramsNoData},
		"Station 还不认得": {"cluster_id=c1", &refusing{}, 200, model.ProgramsStationOld},
		"时间写反了":        {"cluster_id=c1&start=2030-01-01T00:10:00Z&end=2030-01-01T00:00:00Z", answer(usageFixture()), 400, ""},
		"只写了一头":        {"cluster_id=c1&start=2030-01-01T00:10:00Z", answer(usageFixture()), 400, ""},
		"太长":           {"cluster_id=c1&start=2030-01-01T00:00:00Z&end=2030-02-01T00:00:00Z", answer(usageFixture()), 400, ""},
		"没有写哪个环境":      {"", answer(usageFixture()), 400, ""},
		"没有答上来":        {"cluster_id=c1", &genaiOps{err: errors.New("断了")}, 0, ""},
	} {
		h := NewNodeMetricsHandler(nil, c.ops, nil, listedMachine{&model.MachineDetail{ClusterID: "c1", Machine: model.MachineView{Name: "nas"}}})
		for path, serve := range map[string]http.HandlerFunc{"/api/v2/node-metrics/{name}/programs": h.NodePrograms, "/api/v2/machines/{id}/programs": h.MachinePrograms} {
			if name == "没有写哪个环境" && path == "/api/v2/machines/{id}/programs" {
				continue // 是哪个环境由编号认
			}
			req := httptest.NewRequest(http.MethodGet, "/x?"+c.query, nil)
			req.SetPathValue("name", "node-1")
			req.SetPathValue("id", "m1")
			rec := httptest.NewRecorder()
			serve(rec, req)
			if c.code == 0 && rec.Code >= 500 || rec.Code == 400 && c.code == 400 {
				continue
			}
			if rec.Code != c.code {
				t.Errorf("%s %s：%d %s", name, path, rec.Code, rec.Body)
				continue
			}
			contract.AssertValid(t, http.MethodGet, path, rec.Code, rec.Body.Bytes())
			var got model.MachinePrograms
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.State != c.state || (c.state == model.ProgramsOK) != (len(got.Lists) == 1) {
				t.Errorf("%s %s：%s", name, path, rec.Body)
			}
		}
	}
	mac := &model.MachineDetail{ClusterID: "c1", Machine: model.MachineView{Name: "mini"}, Node: &model.NodeMetricsView{}}
	mac.Node.Platform = "darwin"
	rec := httptest.NewRecorder()
	NewNodeMetricsHandler(nil, &genaiOps{err: errors.New("不该问")}, nil, listedMachine{mac}).MachinePrograms(rec, httptest.NewRequest(http.MethodGet, "/api/v2/machines/m1/programs", nil))
	if want := string(model.ProgramsNotOnMac); rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
		t.Errorf("Mac：%d %s", rec.Code, rec.Body)
	}
}
