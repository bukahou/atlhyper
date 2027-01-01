package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/machine"
)

type oneMachine struct{}

func (oneMachine) GetMachine(_ context.Context, id string) (*model.MachineDetail, error) {
	if id != "m1" {
		return nil, nil
	}
	return &model.MachineDetail{ClusterID: "c1", Machine: model.MachineView{Name: "backup-01"}}, nil
}

// machineLogOps 记下问 Station 的，回填满的一页，共 total 条
type machineLogOps struct {
	t     *testing.T
	total int64
	asked *model.CreateCommandRequest
}

func (o *machineLogOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	o.asked = req
	var page command.MachineLogs
	return &command.Result{Success: true, Output: filled(o.t, &page, func(p *command.MachineLogs) {
		p.Total, p.Logs[0].Level, p.Logs[0].Source, p.Origins[0].Source = o.total, logmodel.LevelError, machine.LogSourceContainer, machine.LogSourceFile
	})}, nil
}

func askMachineLogs(t *testing.T, ops *machineLogOps, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	h, mux := NewNodeMetricsHandler(otelQueryStub{}, ops, nil, oneMachine{}), http.NewServeMux()
	mux.HandleFunc("POST /api/v2/machines/{id}/logs/query", h.MachineLogs)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v2/machines/"+id+"/logs/query", strings.NewReader(body)))
	return rec
}

// 问的是登记的那个名字，只在它的集群里问；相对的时间换成绝对的；第一页才要柱图与各来源的条数
func TestMachineLogs(t *testing.T) {
	ops := &machineLogOps{t: t, total: 900}
	rec := askMachineLogs(t, ops, "m1", `{"source":"container","origin":"shop-web","level":"error","query":"refused","since":"1h","limit":50}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/machines/{id}/logs/query", http.StatusOK, rec.Body.Bytes())
	p := ops.asked.Params
	if ops.asked.ClusterID != "c1" || ops.asked.Action != command.ActionQueryMachineLogs || p["machine"] != "backup-01" || p["source"] != "container" || p["origin"] != "shop-web" || p["query"] != "refused" || p["overview"] != true || p["since"] != nil || p["start_time"] == nil {
		t.Errorf("问的 %+v", ops.asked)
	}
	var page struct {
		NextOffset *int `json:"nextOffset"`
		Window     struct {
			From, To time.Time
		} `json:"window"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || page.NextOffset == nil || *page.NextOffset != 1 || page.Window.To.Sub(page.Window.From) != time.Hour {
		t.Errorf("%+v %v", page, err)
	}
	askMachineLogs(t, ops, "m1", `{"startTime":"2026-12-29T05:00:00Z","endTime":"2026-12-29T06:00:00Z","offset":50}`)
	if p := ops.asked.Params; p["overview"] == true || p["start_time"] != "2026-12-29T05:00:00Z" {
		t.Errorf("往后翻的 %+v", p)
	}
}

func TestMachineLogs_Refused(t *testing.T) {
	for name, tc := range map[string]struct {
		id, body string
		status   int
	}{
		"没有这台机器":  {"nobody", `{}`, http.StatusNotFound},
		"不认识的字段":  {"m1", `{"machine":"other"}`, http.StatusBadRequest},
		"没有这种来源":  {"m1", `{"source":"secret"}`, http.StatusBadRequest},
		"只写了哪一个":  {"m1", `{"origin":"shop-web"}`, http.StatusBadRequest},
		"时间写错":    {"m1", `{"since":"yesterday"}`, http.StatusBadRequest},
		"翻得太深":    {"m1", `{"offset":100000}`, http.StatusBadRequest},
		"不是 JSON": {"m1", `x`, http.StatusBadRequest},
	} {
		ops := &machineLogOps{t: t}
		rec := askMachineLogs(t, ops, tc.id, tc.body)
		if rec.Code != tc.status || ops.asked != nil {
			t.Errorf("%s：%d %s，问了 %+v", name, rec.Code, rec.Body, ops.asked)
			continue
		}
		contract.AssertResponse(t, http.MethodPost, "/api/v2/machines/{id}/logs/query", tc.status, rec.Body.Bytes())
	}
}
