package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/apmwindow"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

type fakeBuilder struct {
	out *model.Insight
	err error
	got insight.Request
}

func (f *fakeBuilder) Build(_ context.Context, req insight.Request) (*model.Insight, error) {
	f.got = req
	return f.out, f.err
}

func TestInsight_Responses(t *testing.T) {
	ok := &model.Insight{Scope: "infra", Tone: model.ToneWarn, Headline: model.NewPhrase("infra.ok", map[string]any{"total": 6}),
		Detail:  []model.Phrase{model.NewPhrase("infra.hardware", map[string]any{"node": "node-03", "part": "disk_await"})},
		Actions: []model.InsightAction{{Code: "view_capacity", Target: model.InsightTarget{Kind: "capacity"}}, {Code: "view_incident", Target: model.InsightTarget{Kind: "incident", Ref: "inc-1", Name: "checkout"}}}}
	for name, c := range map[string]struct {
		query string
		b     *fakeBuilder
		code  int
	}{
		"成功":           {"cluster_id=c1&key=x", &fakeBuilder{out: ok}, http.StatusOK},
		"缺 cluster_id": {"", &fakeBuilder{out: ok}, http.StatusBadRequest},
		"数据没就绪":        {"cluster_id=c1", &fakeBuilder{err: insight.ErrNotReady}, http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		NewInsightHandler(c.b, nil).ForScope("infra")(rec, httptest.NewRequest(http.MethodGet, "/api/v2/insights/infra?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if c.code == http.StatusOK {
			if c.b.got.Scope != "infra" || c.b.got.Key != "x" || c.b.got.ClusterID != "c1" {
				t.Errorf("请求 %+v", c.b.got)
			}
			contract.AssertResponse(t, http.MethodGet, "/api/v2/insights/infra", http.StatusOK, rec.Body.Bytes())
		}
	}
}

type fakeInsightWindow struct {
	logs, apm int
	parts     apmwindow.Parts
	got       []command.TimeWindow
	filter    model.LogsFilter
}

func (f *fakeInsightWindow) APMIn(_ context.Context, _ string, w command.TimeWindow, parts apmwindow.Parts) (*model.APMWindow, error) {
	f.apm++
	f.parts = parts
	f.got = append(f.got, w)
	return &model.APMWindow{}, nil
}
func (f *fakeInsightWindow) LogsIn(_ context.Context, _ string, w command.TimeWindow, lf model.LogsFilter) (*model.LogsWindow, error) {
	f.logs++
	f.got = append(f.got, w)
	f.filter = lf
	return &model.LogsWindow{Total: 1}, nil
}

// 日志页那句结论跟柱图同一组筛选：带了任何一项都按窗口现查（快照摘要不分筛选）；按关键词要 logs.read
func TestInsight_LogsFilter(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	serve := func(query string, level int) (*httptest.ResponseRecorder, *fakeInsightWindow) {
		f := &fakeInsightWindow{}
		h := NewInsightHandler(&fakeBuilder{out: &model.Insight{}}, f)
		h.now = func() time.Time { return now }
		req := httptest.NewRequest(http.MethodGet, "/api/v2/insights/logs?cluster_id=c1"+query, nil)
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level}))
		rec := httptest.NewRecorder()
		h.ForScope(insight.ScopeLogs)(rec, req)
		return rec, f
	}
	rec, f := serve("&env=prod&service=checkout&namespace=shop&level=ERROR", middleware.RoleMember)
	if rec.Code != http.StatusOK || f.logs != 1 || f.filter.Env == nil || *f.filter.Env != "prod" || f.filter.Service != "checkout" || f.filter.Namespace != "shop" || f.filter.Level != "ERROR" {
		t.Errorf("带筛选、不带时间：也按筛选现查 %d %+v", rec.Code, f)
	}
	if _, f = serve("&env=", middleware.RoleMember); f.logs != 1 || f.filter.Env == nil || *f.filter.Env != "" {
		t.Errorf("env=（未标环境）也是一项筛选：%+v", f)
	}
	if _, f = serve("", middleware.RoleMember); f.logs != 0 {
		t.Errorf("阳性对照：不带筛选、不带时间照旧用快照：%+v", f)
	}
	if rec, f = serve("&query=timeout", middleware.RoleMember); rec.Code != http.StatusForbidden || f.logs != 0 {
		t.Errorf("按关键词没有 logs.read：403 且不查：%d", rec.Code)
	}
	if rec, f = serve("&query=timeout", middleware.RoleViewer); rec.Code != http.StatusOK || f.filter.Query != "timeout" || f.filter.Kind != command.LogKindApp {
		t.Errorf("有 logs.read：按关键词现查，只数应用日志：%d %+v", rec.Code, f.filter)
	}
	if _, f = serve("&query=timeout", middleware.RoleOperator); f.filter.Kind != command.LogKindAll {
		t.Errorf("有 pod.logs.read：容器日志也数：%+v", f.filter)
	}
	// 别的页不受日志筛选影响
	ff := &fakeInsightWindow{}
	h := NewInsightHandler(&fakeBuilder{out: &model.Insight{}}, ff)
	h.now = func() time.Time { return now }
	h.ForScope("traces")(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/insights/traces?cluster_id=c1&env=prod&level=ERROR", nil))
	if ff.logs != 0 || ff.apm != 0 {
		t.Errorf("链路页不按日志筛选现查：%+v", ff)
	}
}

// 日志、链路、服务三页的结论：页面给的时间窗超出快照覆盖的时间（日志摘要 5 分钟、链路 15 分钟）才现查；不给时用快照
func TestInsight_FollowWindow(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		scope, query string
		logs, apm    int
		parts        apmwindow.Parts
	}{
		"日志 6 小时": {"logs", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 1, 0, apmwindow.Parts{}},
		"链路 6 小时": {"traces", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 0, 1, apmwindow.Parts{Topology: true}},
		"日志最近 15 分钟（摘要只有 5 分钟）": {"logs", "&from=2026-12-02T11:45:00Z&to=2026-12-02T12:00:00Z", 1, 0, apmwindow.Parts{}},
		// 快照的摘要只数应用日志，柱图两类都数：日志页一律与柱图同一个查询，两处的条数才对得上
		"日志最近 5 分钟":        {"logs", "&since=5m", 1, 0, apmwindow.Parts{}},
		"链路最近 15 分钟":       {"traces", "&from=2026-12-02T11:45:00Z&to=2026-12-02T12:00:00Z", 0, 0, apmwindow.Parts{}},
		"不给时间窗":            {"traces", "", 0, 0, apmwindow.Parts{}},
		"服务列表 7 天":         {"services", "&since=7d", 0, 1, apmwindow.Parts{}},
		"依赖图 24 小时":        {"map", "&since=24h", 0, 1, apmwindow.Parts{Topology: true}},
		"服务详情 1 小时（要接口统计）": {"service", "&key=shop/api&since=1h", 0, 1, apmwindow.Parts{Topology: true, Operations: true}},
		"服务列表最近 15 分钟":     {"services", "&since=15m", 0, 0, apmwindow.Parts{}},
		"别的页不现查":           {"infra", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 0, 0, apmwindow.Parts{}},
	} {
		b := &fakeBuilder{out: &model.Insight{}}
		f := &fakeInsightWindow{}
		h := NewInsightHandler(b, f)
		h.now = func() time.Time { return now }
		rec := httptest.NewRecorder()
		h.ForScope(c.scope)(rec, httptest.NewRequest(http.MethodGet, "/api/v2/insights/"+c.scope+"?cluster_id=c1"+c.query, nil))
		if f.logs != c.logs || f.apm != c.apm || rec.Code != http.StatusOK {
			t.Errorf("%s：logs=%d apm=%d code=%d", name, f.logs, f.apm, rec.Code)
		}
		if c.logs == 1 && b.got.Logs == nil || c.apm == 1 && b.got.APM == nil {
			t.Errorf("%s：现查的数据要交给规则 %+v", name, b.got)
		}
		if f.parts != c.parts {
			t.Errorf("%s：另查 %+v，应为 %+v", name, f.parts, c.parts)
		}
	}
}

// 页面给的是相对范围（since）时，发给 Agent 的窗口与页面自己的查询同一种写法（落到同一份缓存，不多查一次）
func TestInsight_SinceSameWindowAsPage(t *testing.T) {
	b := &fakeBuilder{out: &model.Insight{}}
	f := &fakeInsightWindow{}
	h := NewInsightHandler(b, f)
	rec := httptest.NewRecorder()
	h.ForScope("traces")(rec, httptest.NewRequest(http.MethodGet, "/api/v2/insights/traces?cluster_id=c1&since=7d", nil))
	if len(f.got) != 1 || f.got[0] != (command.TimeWindow{Since: "7d"}) {
		t.Errorf("发给 Agent 的窗口 %+v，want 照原样 Since 7d（由现查的一侧按页面同一规则换算）", f.got)
	}
	if b.got.To.Sub(b.got.From) != 7*24*time.Hour {
		t.Errorf("交给规则的起止 %v ~ %v", b.got.From, b.got.To)
	}
}

// 日志页不带时间、带筛选现查时看的时间窗与柱图的默认同一个（logmodel.DefaultWindow），别的页仍是 insightDefaultWindow
func TestInsight_LogsDefaultWindowSameAsHistogram(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	f := &fakeInsightWindow{}
	h := NewInsightHandler(&fakeBuilder{out: &model.Insight{}}, f)
	h.now = func() time.Time { return now }
	req := httptest.NewRequest(http.MethodGet, "/api/v2/insights/logs?cluster_id=c1&service=checkout", nil)
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleMember}))
	h.ForScope(insight.ScopeLogs)(httptest.NewRecorder(), req)
	if len(f.got) != 1 {
		t.Fatalf("带筛选现查：%+v", f)
	}
	from, _ := time.Parse(time.RFC3339Nano, f.got[0].StartTime)
	to, _ := time.Parse(time.RFC3339Nano, f.got[0].EndTime)
	if to.Sub(from) != logmodel.DefaultWindow {
		t.Errorf("日志页结论的默认时间窗 = %v，want %v", to.Sub(from), logmodel.DefaultWindow)
	}
	if defaultWindowFor(insight.ScopeTraces) != time.Hour {
		t.Errorf("别的页不变：%v", defaultWindowFor(insight.ScopeTraces))
	}
}

// 事件页那句带看的人的时区（与事件页的汇总同一个 tz）：交给规则；不是 IANA 名时 400
func TestInsight_ViewerZone(t *testing.T) {
	b := &fakeBuilder{out: &model.Insight{Scope: "incidents", Tone: model.ToneOK, Headline: model.NewPhrase("incidents.quiet_week", nil)}}
	rec := httptest.NewRecorder()
	NewInsightHandler(b, nil).ForScope("incidents")(rec, httptest.NewRequest(http.MethodGet, "/api/v2/insights/incidents?cluster_id=c1&tz=Asia/Tokyo", nil))
	if rec.Code != http.StatusOK || b.got.Loc == nil || b.got.Loc.String() != "Asia/Tokyo" {
		t.Fatalf("%d %v", rec.Code, b.got.Loc)
	}
	rec = httptest.NewRecorder()
	NewInsightHandler(b, nil).ForScope("incidents")(rec, httptest.NewRequest(http.MethodGet, "/api/v2/insights/incidents?cluster_id=c1&tz=Local", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("服务器本地时区不收：%d", rec.Code)
	}
}
