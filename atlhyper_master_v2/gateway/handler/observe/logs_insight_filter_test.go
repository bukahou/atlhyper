package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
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

// summarySource 快照里的日志摘要（不分筛选）：500 条、错误 45
type summarySource struct{}

func (summarySource) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{LogsSummary: &logmodel.Summary{TotalEntries: 500, SeverityCounts: map[string]int64{"ERROR": 45}}}}, nil
}
func (summarySource) GetAIOpsIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return nil, 0, nil
}

func asViewer(r *http.Request) *http.Request {
	return r.WithContext(middleware.WithPrincipal(r.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleViewer}))
}

// 日志页选了一个环境：那句结论里的每个数（共几条、其中错误几条）与同一组筛选的柱图一致；查询与柱图同一组参数（不多查一条）
func TestLogsInsight_FollowsPageFilter(t *testing.T) {
	for name, query := range map[string]string{
		"顶栏 24 小时 + 环境":  "&since=24h&env=prod",
		"不带时间（快照覆盖）+ 环境": "&env=prod",
	} {
		ops := &envHistogramOps{}
		obs := NewObserveHandler(ops, nil)
		rec := httptest.NewRecorder()
		obs.LogsHistogram(rec, asViewer(httptest.NewRequest(http.MethodGet, "/api/v2/observe/logs/histogram?cluster_id=c1&since=24h&env=prod", nil)))
		var hist struct {
			Data struct {
				Total  int64                `json:"total"`
				Levels logmodel.LevelCounts `json:"levels"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &hist); err != nil || hist.Data.Total != 10 {
			t.Fatalf("%s：柱图 %s", name, rec.Body)
		}

		ins := handler.NewInsightHandler(insight.NewInsightService(insight.Sources{Resource: summarySource{}}), obs)
		rec = httptest.NewRecorder()
		ins.ForScope(insight.ScopeLogs)(rec, asViewer(httptest.NewRequest(http.MethodGet, "/api/v2/insights/logs?cluster_id=c1"+query, nil)))
		var got model.Insight
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if got.Headline.Code != insight.CodeLogsErrors || got.Headline.Params["total"] != float64(hist.Data.Total) || got.Headline.Params["count"] != float64(hist.Data.Levels.Error) {
			t.Errorf("%s：结论 %+v，柱图共 %d 条、错误 %d 条", name, got.Headline, hist.Data.Total, hist.Data.Levels.Error)
		}
		if len(got.Detail) != 0 {
			t.Errorf("%s：按筛选现查时不点名服务（快照摘要不分筛选）：%+v", name, got.Detail)
		}
		if env, _ := ops.sent[len(ops.sent)-1]["env"].(string); env != "prod" {
			t.Errorf("%s：结论现查要带页面的环境：%v", name, ops.sent)
		}
	}
}

// 阳性对照：没有任何筛选、不带时间时照旧用快照的摘要（不现查）
func TestLogsInsight_NoFilterUsesSnapshot(t *testing.T) {
	ops := &envHistogramOps{}
	ins := handler.NewInsightHandler(insight.NewInsightService(insight.Sources{Resource: summarySource{}}), NewObserveHandler(ops, nil))
	rec := httptest.NewRecorder()
	ins.ForScope(insight.ScopeLogs)(rec, asViewer(httptest.NewRequest(http.MethodGet, "/api/v2/insights/logs?cluster_id=c1", nil)))
	var got model.Insight
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if len(ops.sent) != 0 || got.Headline.Params["total"] != float64(500) {
		t.Errorf("不带筛选：用快照（500 条），不现查：%v %+v", ops.sent, got.Headline)
	}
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
