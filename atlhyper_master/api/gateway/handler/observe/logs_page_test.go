package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
	logmodel "AtlHyper/model/log"
)

// logsPageOps 记下发给 Agent 的参数，回给定条数的日志与总数
type logsPageOps struct {
	got   *map[string]any
	rows  int
	total int64
	attrs map[string]string // 每条日志都带着的字段
}

func (o logsPageOps) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	*o.got = req.Params
	res := logmodel.QueryResult{Total: o.total, Logs: make([]logmodel.Entry, o.rows)}
	for i := range res.Logs {
		res.Logs[i].Attributes = o.attrs
	}
	b, _ := json.Marshal(res)
	return &command.Result{Success: true, Output: string(b)}, nil
}

type logsPageBody struct {
	Data struct {
		Logs       []logmodel.Entry `json:"logs"`
		Total      int64            `json:"total"`
		NextOffset *int             `json:"nextOffset"`
		MaxRows    int              `json:"maxRows"`
		Window     *struct {
			From time.Time `json:"from"`
			To   time.Time `json:"to"`
		} `json:"window"`
	} `json:"data"`
}

func postLogs(t *testing.T, ops logsPageOps, body string) (*httptest.ResponseRecorder, logsPageBody) {
	t.Helper()
	return postLogsAs(t, middleware.RoleViewer, ops, body)
}

func postLogsAs(t *testing.T, level int, ops logsPageOps, body string) (*httptest.ResponseRecorder, logsPageBody) {
	t.Helper()
	h := NewObserveHandler(ops, otelQueryStub{})
	req := httptest.NewRequest(http.MethodPost, "/api/v2/observe/logs/query", strings.NewReader(body))
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level}))
	rec := httptest.NewRecorder()
	h.LogsQuery(rec, req)
	var out logsPageBody
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

// 相对时间窗换成绝对的起止下发，并在响应里写明：页面暂停刷新、往前翻时按这段时间固定住
func TestLogsQuery_ResolvesWindowAndNextOffset(t *testing.T) {
	var got map[string]any
	before := time.Now()
	rec, out := postLogs(t, logsPageOps{got: &got, rows: 50, total: 12472}, `{"cluster_id":"c1","since":"1h","limit":50}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got["since"] != nil || got["start_time"] == nil || got["end_time"] == nil {
		t.Errorf("下发绝对起止、不带 since：%v", got)
	}
	w := out.Data.Window
	if w == nil || w.To.Before(before.Add(-time.Second)) || w.To.Sub(w.From) != time.Hour {
		t.Fatalf("响应写明这一页取的哪一小时：%+v", w)
	}
	if out.Data.NextOffset == nil || *out.Data.NextOffset != 50 || out.Data.MaxRows != command.MaxLogRows {
		t.Errorf("还有更早的：下一页从 50 起，最多 %d 条：%+v", command.MaxLogRows, out.Data)
	}
}

// 固定住的时间窗往前翻：照传；到了上限或没有更早的，不再给下一页
func TestLogsQuery_PinnedWindowPagingStopsAtCap(t *testing.T) {
	var got map[string]any
	from, to := "2026-01-04T00:00:00Z", "2026-01-04T01:00:00Z"
	body := `{"cluster_id":"c1","start_time":"` + from + `","end_time":"` + to + `","limit":50,"offset":`
	_, out := postLogs(t, logsPageOps{got: &got, rows: 50, total: 12472}, body+`1950}`)
	if got["start_time"] != from || got["end_time"] != to || out.Data.NextOffset != nil {
		t.Errorf("翻到上限：照传起止、不再给下一页：%v %+v", got, out.Data)
	}
	_, out = postLogs(t, logsPageOps{got: &got, rows: 20, total: 120}, body+`100}`)
	if out.Data.NextOffset != nil {
		t.Errorf("没有更早的了：%+v", out.Data)
	}
	rec, _ := postLogs(t, logsPageOps{got: &got, rows: 50, total: 12472}, body+`1951}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("超过上限 400：%d", rec.Code)
	}
}

// 按链路查（不带时间窗）：不加时间条件，window 为 null
func TestLogsQuery_TraceWithoutWindow(t *testing.T) {
	var got map[string]any
	_, out := postLogs(t, logsPageOps{got: &got, rows: 3, total: 3}, `{"cluster_id":"c1","trace_id":"t1","limit":500}`)
	if got["start_time"] != nil || got["since"] != nil || out.Data.Window != nil {
		t.Errorf("按链路查不带时间窗：%v %+v", got, out.Data.Window)
	}
}

// 字段里写着是哪次请求的带上方法、状态、耗时；没有写的不带，正文照给
func TestLogsQuery_Request(t *testing.T) {
	var got map[string]any
	_, out := postLogs(t, logsPageOps{got: &got, rows: 1, total: 1, attrs: map[string]string{"method": "GET", "path": "/orders", "status": "503", "duration_ms": "12"}}, `{"cluster_id":"c1"}`)
	if r := out.Data.Logs[0].Request; r == nil || r.Method != "GET" || *r.Status != 503 || !r.Failed || *r.DurationMs != 12 {
		t.Errorf("带着请求的：%+v", r)
	}
	if _, out = postLogs(t, logsPageOps{got: &got, rows: 1, total: 1, attrs: map[string]string{"user": "alice"}}, `{"cluster_id":"c1"}`); len(out.Data.Logs) != 1 || out.Data.Logs[0].Request != nil {
		t.Errorf("没有写的：%+v", out.Data.Logs)
	}
}

// 读正文时不点名：看不到容器日志的人只给应用日志，看得到的两类都给
func TestLogsQuery_UnnamedKindFollowsPermission(t *testing.T) {
	for level, want := range map[int]string{middleware.RoleViewer: command.LogKindApp, middleware.RoleOperator: model.LogKindFor(true)} {
		var got map[string]any
		if rec, _ := postLogsAs(t, level, logsPageOps{got: &got, rows: 1, total: 1}, `{"cluster_id":"c1"}`); rec.Code != http.StatusOK || got["kind"] != want {
			t.Errorf("%d 级：%d %v，want %s", level, rec.Code, got["kind"], want)
		}
	}
}

// 只看容器输出的正文要 pod.logs.read：没有的人直接拒绝，不下发
func TestLogsQuery_ContainerNeedsPodLogs(t *testing.T) {
	var got map[string]any
	if rec, _ := postLogs(t, logsPageOps{got: &got, rows: 1, total: 1}, `{"cluster_id":"c1","kind":"container"}`); rec.Code != http.StatusForbidden || got != nil {
		t.Errorf("%d %v", rec.Code, got)
	}
	if rec, _ := postLogs(t, logsPageOps{got: &got, rows: 1, total: 1}, `{"cluster_id":"c1","kind":"app"}`); rec.Code != http.StatusOK || got["kind"] != command.LogKindApp {
		t.Errorf("只看应用的谁都能看：%d %v", rec.Code, got)
	}
	if rec, _ := postLogsAs(t, middleware.RoleOperator, logsPageOps{got: &got, rows: 1, total: 1}, `{"cluster_id":"c1","kind":"container"}`); rec.Code != http.StatusOK || got["kind"] != command.LogKindContainer {
		t.Errorf("看得到容器日志的人：%d %v", rec.Code, got)
	}
}

// 站点给的字段是 null（或没带）时给页面空对象：规格写的是一定有，页面不再另外兜底
func TestLogsQuery_EmptyFieldsNotNull(t *testing.T) {
	var got map[string]any
	rec, _ := postLogs(t, logsPageOps{got: &got, rows: 1, total: 1}, `{"cluster_id":"c1","since":"1h"}`)
	for _, want := range []string{`"attributes":{}`, `"resource":{}`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("应有 %s：%s", want, rec.Body)
		}
	}
}
