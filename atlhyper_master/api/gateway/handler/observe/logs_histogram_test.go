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

// 不给时间时柱图与列表的时间窗都是 logmodel.DefaultWindow（结论、Agent 的默认同一个）
func TestLogsDefaultWindow_OneDefinition(t *testing.T) {
	if _, minutes, msg := histogramWindow("", "", ""); msg != "" || minutes != int(logmodel.DefaultWindow/time.Minute) {
		t.Errorf("柱图默认：%d %s", minutes, msg)
	}
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	p := command.QueryLogsParams{}
	w, msg := pinLogsWindow(&p, now)
	if msg != "" || w == nil || w.To.Sub(w.From) != logmodel.DefaultWindow {
		t.Errorf("列表默认：%+v %s", w, msg)
	}
}

// 总览的日志卡片只数应用日志：kind=app 谁都能要（只是少数一些）；带关键词时权限照旧另判、不会因此多给；别的写法不收
func TestLogsHistogram_AppOnly(t *testing.T) {
	for _, level := range []int{middleware.RoleMember, middleware.RoleOperator} {
		if rec, ops := serveHistogram(level, "&kind=app"); rec.Code != http.StatusOK || ops.params["kind"] != command.LogKindApp {
			t.Errorf("%d 级：%d %v", level, rec.Code, ops.params["kind"])
		}
	}
	if _, ops := serveHistogram(middleware.RoleMember, ""); ops.params["kind"] != nil {
		t.Errorf("不带时两类都数：%v", ops.params["kind"])
	}
	if _, ops := serveHistogram(middleware.RoleOperator, "&kind=app&query=x"); ops.params["kind"] != command.LogKindApp {
		t.Errorf("看得到容器日志的人也能只要应用日志：%v", ops.params["kind"])
	}
	if rec, ops := serveHistogram(middleware.RoleViewer, "&kind=all&query=x"); rec.Code != http.StatusBadRequest || ops.params != nil {
		t.Errorf("别的写法不收：%d", rec.Code)
	}
	// 只看容器输出：数几条谁都能看；按关键词数等于在读正文，要看得到容器日志的人
	if rec, ops := serveHistogram(middleware.RoleMember, "&kind=container"); rec.Code != http.StatusOK || ops.params["kind"] != command.LogKindContainer {
		t.Errorf("只数容器输出：%d %v", rec.Code, ops.params["kind"])
	}
	if rec, ops := serveHistogram(middleware.RoleViewer, "&kind=container&query=x"); rec.Code != http.StatusForbidden || ops.params != nil {
		t.Errorf("按关键词数容器输出：%d", rec.Code)
	}
	if _, ops := serveHistogram(middleware.RoleViewer, "&query=x"); ops.params["kind"] != command.LogKindApp {
		t.Errorf("按关键词数、没有点名：看不到容器日志的人只数应用日志，实际 %v", ops.params["kind"])
	}
	if rec, ops := serveHistogram(middleware.RoleOperator, "&kind=container&query=x"); rec.Code != http.StatusOK || ops.params["kind"] != command.LogKindContainer {
		t.Errorf("看得到容器日志的人：%d %v", rec.Code, ops.params["kind"])
	}
}

func TestLogSources(t *testing.T) {
	n := int64(7)
	h := &logmodel.HistogramResult{Total: 10, Services: []logmodel.ServiceEnvCount{{Service: "checkout", Count: 6}, {Service: "", Environment: "", Count: 3}, {Service: "", Environment: "dev", Count: 1}}}
	if s := logSourcesOf("", h); *s.App != 6 || *s.Container != 4 {
		t.Errorf("两类都数：%d %d", *s.App, *s.Container)
	}
	if s := logSourcesOf(command.LogKindApp, &logmodel.HistogramResult{Total: 6, ContainerLogs: &n}); *s.App != 6 || *s.Container != 7 {
		t.Errorf("只数应用的：%d %d", *s.App, *s.Container)
	}
	if s := logSourcesOf(command.LogKindContainer, &logmodel.HistogramResult{Total: 4}); s.App != nil || *s.Container != 4 {
		t.Errorf("只数容器输出时说不出应用有几条：%+v", s)
	}
}
