package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// histogramOps 记下发给 Agent 的参数
type histogramOps struct{ params map[string]any }

func (o *histogramOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	o.params = req.Params
	return &command.Result{Success: true, Output: `{"buckets":[]}`}, nil
}

func serveHistogram(level int, query string) (*httptest.ResponseRecorder, *histogramOps) {
	ops := &histogramOps{}
	h := NewObserveHandler(ops, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v2/observe/logs/histogram?cluster_id=c1&since=1h"+query, nil)
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level}))
	rec := httptest.NewRecorder()
	h.LogsHistogram(rec, req)
	return rec, ops
}

// 按关键词数日志等于在读日志正文：要 logs.read
func TestLogsHistogram_KeywordNeedsLogsRead(t *testing.T) {
	rec, ops := serveHistogram(middleware.RoleMember, "&query=password")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("0 级带关键词应 403，得到 %d", rec.Code)
	}
	var body struct{ Code string }
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Code != "forbidden_field" {
		t.Errorf("code = %q", body.Code)
	}
	if ops.params != nil {
		t.Error("被拒的查询不应下发给 Agent")
	}

	if rec, _ := serveHistogram(middleware.RoleMember, ""); rec.Code != http.StatusOK {
		t.Errorf("0 级不带关键词应可用，得到 %d", rec.Code)
	}
	if rec, ops := serveHistogram(middleware.RoleViewer, "&query=password"); rec.Code != http.StatusOK || ops.params["query"] != "password" {
		t.Errorf("1 级带关键词应可用，得到 %d %v", rec.Code, ops.params["query"])
	}
}
