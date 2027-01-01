package observe

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
)

// 柱图（0 级可看）按环境筛：带了 env（含空值 = 未标环境）才下发；不带时与以前一样不下发这一项
func TestLogsHistogram_Env(t *testing.T) {
	_, ops := serveHistogram(middleware.RoleMember, "&env=dev")
	if ops.params["env"] != "dev" {
		t.Errorf("env=dev：%v", ops.params)
	}
	_, ops = serveHistogram(middleware.RoleMember, "&env=")
	if v, ok := ops.params["env"]; !ok || v != "" {
		t.Errorf("env=（未标环境）：%v", ops.params)
	}
	_, ops = serveHistogram(middleware.RoleMember, "")
	if _, ok := ops.params["env"]; ok {
		t.Errorf("不带 env：不下发：%v", ops.params)
	}
	rec, ops := serveHistogram(middleware.RoleMember, "&env="+strings.Repeat("x", 200))
	if rec.Code != http.StatusBadRequest || ops.params != nil {
		t.Errorf("超长的 env：400 且不下发：%d", rec.Code)
	}
	_, ops = serveHistogram(middleware.RoleMember, "&env_group=production")
	if ops.params["env_group"] != "production" {
		t.Errorf("按组筛没下发：%v", ops.params)
	}
	if rec, ops = serveHistogram(middleware.RoleMember, "&env_group=Prod"); rec.Code != http.StatusBadRequest || ops.params != nil {
		t.Errorf("不认识的组：400 且不下发：%d %v", rec.Code, ops.params)
	}
}

// 日志列表按环境筛：请求体的 env 原样下发
func TestLogsQuery_Env(t *testing.T) {
	ops := &histogramOps{}
	h := NewObserveHandler(ops, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v2/observe/logs/query", strings.NewReader(`{"cluster_id":"c1","service":"checkout","env":"prod","env_group":"production"}`))
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleViewer}))
	rec := httptest.NewRecorder()
	h.LogsQuery(rec, req)
	if ops.params["env"] != "prod" || ops.params["env_group"] != "production" || ops.params["service"] != "checkout" {
		t.Errorf("%d %v", rec.Code, ops.params)
	}
}
