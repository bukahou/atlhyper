package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// paramsOps 记下发给 Agent 的每条查询的参数，回一份空结果
type paramsOps struct{ sent []map[string]any }

func (o *paramsOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	o.sent = append(o.sent, req.Params)
	return &command.Result{Success: true, Output: `null`}, nil
}

// 结论接口现查的窗口与页面自己的查询发给 Agent 的参数一样（同一份缓存，不多查一次）
func TestInsightWindow_SameParamsAsPage(t *testing.T) {
	page := &paramsOps{}
	h := NewObserveHandler(page, nil)
	if _, err := h.FetchAPMWindow(httptest.NewRequest(http.MethodGet, "/x?time_range=7d", nil), "c1", true); err != nil {
		t.Fatal(err)
	}
	ins := &paramsOps{}
	if _, err := NewObserveHandler(ins, nil).APMIn(context.Background(), "c1", command.TimeWindow{Since: "7d"}, true); err != nil {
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
	if _, err := NewObserveHandler(ins, nil).LogsIn(context.Background(), "c1", command.TimeWindow{Since: "7d"}); err != nil {
		t.Fatal(err)
	}
	pj, _ := json.Marshal(page.sent)
	ij, _ := json.Marshal(ins.sent)
	if len(page.sent) != 1 || string(pj) != string(ij) {
		t.Errorf("日志条数：页面 %s\n结论 %s", pj, ij)
	}
}
