package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// envHistogramOps 按下发的环境回不同的柱图：prod 10 条（错误 3），不分环境 100 条（错误 5）
type envHistogramOps struct{ sent []map[string]any }

func (o *envHistogramOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	o.sent = append(o.sent, req.Params)
	out := `{"buckets":[{"timestamp":"2026-12-02T11:00:00Z","severity":"ERROR","count":5},{"timestamp":"2026-12-02T11:00:00Z","severity":"INFO","count":95}],"total":100,"levels":{"error":5,"warn":0,"info":95,"other":0},"points":[],"namespaces":[],
		"services":[{"service":"checkout","environment":"prod","count":60},{"service":"checkout","environment":"dev","count":30},{"service":"gateway","count":10}]}`
	if env, ok := req.Params["env"].(string); ok && env == "prod" {
		out = `{"buckets":[{"timestamp":"2026-12-02T11:00:00Z","severity":"ERROR","count":3},{"timestamp":"2026-12-02T11:00:00Z","severity":"INFO","count":7}],"total":10,"levels":{"error":3,"warn":0,"info":7,"other":0},"points":[],"namespaces":[],
			"services":[{"service":"checkout","environment":"prod","count":10}]}`
	}
	return &command.Result{Success: true, Output: out}, nil
}

func asViewer(r *http.Request) *http.Request {
	return r.WithContext(middleware.WithPrincipal(r.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleViewer}))
}

// 柱图旁的服务分布按（服务，环境）一行：同名服务两个环境分成两行、标出靠环境分开；名字唯一的不标（旧版 Agent 不带环境时与以前一样）
func TestLogsHistogram_ServiceFacetsByEnv(t *testing.T) {
	ops := &envHistogramOps{}
	rec := httptest.NewRecorder()
	NewObserveHandler(ops, nil).LogsHistogram(rec, asViewer(httptest.NewRequest(http.MethodGet, "/api/v2/observe/logs/histogram?cluster_id=c1&since=1h", nil)))
	var view struct {
		Data struct {
			Services []model.LogServiceFacet `json:"services"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	want := []model.LogServiceFacet{
		{Service: "checkout", Environment: "prod", Count: 60, DistinguishBy: model.DistinguishEnvironment},
		{Service: "checkout", Environment: "dev", Count: 30, DistinguishBy: model.DistinguishEnvironment},
		{Service: "gateway", Environment: "", Count: 10, DistinguishBy: model.DistinguishNone},
	}
	if len(view.Data.Services) != len(want) {
		t.Fatalf("服务分布：%+v", view.Data.Services)
	}
	for i := range want {
		if view.Data.Services[i] != want[i] {
			t.Errorf("第 %d 行：%+v want %+v", i, view.Data.Services[i], want[i])
		}
	}
}

// 旧版 Agent（服务分布不带环境）：每个名字一行、不标，与以前一样
func TestLogServiceFacetsOf_OldAgent(t *testing.T) {
	got := model.LogServiceFacetsOf([]logmodel.ServiceEnvCount{{Service: "checkout", Count: 5}, {Service: "gateway", Count: 3}})
	if len(got) != 2 || got[0].DistinguishBy != "" || got[1].DistinguishBy != "" || got[0].Environment != "" {
		t.Errorf("%+v", got)
	}
	if got := model.LogServiceFacetsOf(nil); got == nil || len(got) != 0 {
		t.Errorf("没有：空列表（⛔ nil）：%v", got)
	}
}
