package observe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/apmwindow"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// paramsOps 记下发给 Agent 的每条查询的参数，回一份空结果。一页的几条查询一起发出，先后不定：按子动作排
type paramsOps struct {
	mu   sync.Mutex
	sent []map[string]any
}

func (o *paramsOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sent = append(o.sent, req.Params)
	slices.SortFunc(o.sent, func(a, b map[string]any) int {
		return strings.Compare(fmt.Sprint(a["sub_action"]), fmt.Sprint(b["sub_action"]))
	})
	return &command.Result{Success: true, Output: `null`}, nil
}

var allParts = apmwindow.Parts{Topology: true, Operations: true}

// 结论接口现查的窗口与页面自己的查询发给 Agent 的参数一样（同一份缓存，不多查一次）
func TestInsightWindow_SameParamsAsPage(t *testing.T) {
	page := &paramsOps{}
	h := NewObserveHandler(page, nil)
	if _, err := h.FetchAPMWindow(httptest.NewRequest(http.MethodGet, "/x?time_range=7d", nil), "c1", handler.APMRequest{Parts: allParts}); err != nil {
		t.Fatal(err)
	}
	ins := &paramsOps{}
	if _, err := NewObserveHandler(ins, nil).APMIn(context.Background(), "c1", command.TimeWindow{Since: "7d"}, allParts); err != nil {
		t.Fatal(err)
	}
	if len(page.sent) == 0 || !reflect.DeepEqual(page.sent, ins.sent) {
		t.Errorf("服务统计：页面 %v\n结论 %v", page.sent, ins.sent)
	}

	page = &paramsOps{}
	req := httptest.NewRequest(http.MethodGet, "/x?cluster_id=c1&since=7d", nil)
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{}))
	NewObserveHandler(page, nil).LogsHistogram(httptest.NewRecorder(), req)
	ins = &paramsOps{}
	if _, err := NewObserveHandler(ins, nil).LogsIn(context.Background(), "c1", command.TimeWindow{Since: "7d"}, model.LogsFilter{}); err != nil {
		t.Fatal(err)
	}
	pj, _ := json.Marshal(page.sent)
	ij, _ := json.Marshal(ins.sent)
	if len(page.sent) != 1 || string(pj) != string(ij) {
		t.Errorf("日志条数：页面 %s\n结论 %s", pj, ij)
	}

	// 带了筛选（服务、命名空间、级别、关键词、环境）：同样与柱图一组参数
	page = &paramsOps{}
	req = httptest.NewRequest(http.MethodGet, "/x?cluster_id=c1&since=7d&service=checkout&namespace=shop&level=ERROR&query=timeout&env=prod", nil)
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleViewer}))
	NewObserveHandler(page, nil).LogsHistogram(httptest.NewRecorder(), req)
	ins = &paramsOps{}
	prod := "prod"
	f := model.LogsFilter{Service: "checkout", Namespace: "shop", Level: "ERROR", Query: "timeout", Env: &prod, Kind: command.LogKindApp} // 网关按 1 级的权限给的
	if _, err := NewObserveHandler(ins, nil).LogsIn(context.Background(), "c1", command.TimeWindow{Since: "7d"}, f); err != nil {
		t.Fatal(err)
	}
	pj, _ = json.Marshal(page.sent)
	ij, _ = json.Marshal(ins.sent)
	if len(page.sent) != 1 || string(pj) != string(ij) {
		t.Errorf("带筛选的日志条数：页面 %s\n结论 %s", pj, ij)
	}
}

// subActions 发出的查询的子动作与窗口
func subActions(sent []map[string]any) []string {
	var out []string
	for _, p := range sent {
		s, _ := p["sub_action"].(string)
		if svc, _ := p["service"].(string); svc != "" {
			s += ":" + svc
		}
		if since, _ := p["since"].(string); since != "" {
			s += "@" + since
		}
		out = append(out, s)
	}
	return out
}

// 服务列表不查拓扑（用不上，而它最重）。服务列表与详情的曲线跟页面的时间窗：按窗口查分桶曲线（列表查各服务的，详情只查这个服务的）；最近 15 分钟（快照）时也查这 15 分钟的曲线
func TestFetchAPMWindow_Series(t *testing.T) {
	for name, c := range map[string]struct {
		query string
		want  handler.APMRequest
		subs  []string
	}{
		"列表 7 天":      {"time_range=7d", handler.APMRequest{Series: true}, []string{"list_services@10080m", "services_series@10080m"}},
		"列表最近 15 分钟":  {"time_range=15m", handler.APMRequest{Series: true}, []string{"services_series@15m"}},
		"依赖图不要曲线":     {"time_range=7d", handler.APMRequest{Parts: apmwindow.Parts{Topology: true}}, []string{"get_topology@10080m", "list_services@10080m"}},
		"详情只查这个服务的曲线": {"time_range=24h", handler.APMRequest{Parts: allParts, Series: true, Service: "api", Namespace: "shop"}, []string{"get_topology@1440m", "list_operations@1440m", "list_services@1440m", "service_series:api@1440m"}},
	} {
		ops := &paramsOps{}
		if _, err := NewObserveHandler(ops, nil).FetchAPMWindow(httptest.NewRequest(http.MethodGet, "/x?"+c.query, nil), "c1", c.want); err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if got := subActions(ops.sent); !reflect.DeepEqual(got, c.subs) {
			t.Errorf("%s：发出 %v，want %v", name, got, c.subs)
		}
	}
}

// 日志页「对照」那条服务曲线（≤ 60 分钟也一样）按时间桶查，不读快照里每分钟采一次的 15 分钟滚动统计
func TestAPMServiceSeries_AlwaysBucketed(t *testing.T) {
	snap := &cluster.OTelSnapshot{
		APMServices:   []apm.APMService{{Name: "shop", Namespace: "prod"}},
		APMTimeSeries: []cluster.APMServiceTimeSeries{{ServiceName: "shop", Namespace: "prod", Points: []cluster.APMTimePoint{{Timestamp: time.Now().Add(-time.Minute), RPS: 1, SuccessRate: 1, P95Ms: 9}}}},
	}
	ops := &paramsOps{}
	h := NewObserveHandler(ops, otelQueryStub{otel: snap})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/traces/services/{name}/series", h.APMServiceSeries)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces/services/shop/series?cluster_id=c1&minutes=30", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := subActions(ops.sent); !reflect.DeepEqual(got, []string{"service_series:shop@30m"}) {
		t.Errorf("发出 %v，want 按时间桶查 service_series", got)
	}
}
