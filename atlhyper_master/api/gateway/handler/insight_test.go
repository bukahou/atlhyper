package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/insight"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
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
	apm   int
	parts apmwindow.Parts
	got   []command.TimeWindow
}

func (f *fakeInsightWindow) APMIn(_ context.Context, _ string, w command.TimeWindow, parts apmwindow.Parts) (*model.APMWindow, error) {
	f.apm++
	f.parts = parts
	f.got = append(f.got, w)
	return &model.APMWindow{}, nil
}

// 服务三页的结论：页面给的时间窗超出快照覆盖的 15 分钟才现查；不给时用快照
func TestInsight_FollowWindow(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		scope, query string
		apm          int
		parts        apmwindow.Parts
	}{
		"依赖图 6 小时":         {"map", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 1, apmwindow.Parts{Topology: true}},
		"依赖图最近 15 分钟":      {"map", "&from=2026-12-02T11:45:00Z&to=2026-12-02T12:00:00Z", 0, apmwindow.Parts{}},
		"不给时间窗":            {"map", "", 0, apmwindow.Parts{}},
		"服务列表 7 天":         {"services", "&since=7d", 1, apmwindow.Parts{}},
		"依赖图 24 小时":        {"map", "&since=24h", 1, apmwindow.Parts{Topology: true}},
		"服务详情 1 小时（要接口统计）": {"service", "&key=shop/api&since=1h", 1, apmwindow.Parts{Topology: true, Operations: true}},
		"服务列表最近 15 分钟":     {"services", "&since=15m", 0, apmwindow.Parts{}},
		"别的页不现查":           {"infra", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 0, apmwindow.Parts{}},
	} {
		b := &fakeBuilder{out: &model.Insight{}}
		f := &fakeInsightWindow{}
		h := NewInsightHandler(b, f)
		h.now = func() time.Time { return now }
		rec := httptest.NewRecorder()
		h.ForScope(c.scope)(rec, httptest.NewRequest(http.MethodGet, "/api/v2/insights/"+c.scope+"?cluster_id=c1"+c.query, nil))
		if f.apm != c.apm || rec.Code != http.StatusOK {
			t.Errorf("%s：apm=%d code=%d", name, f.apm, rec.Code)
		}
		if c.apm == 1 && b.got.APM == nil {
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
	h.ForScope("map")(rec, httptest.NewRequest(http.MethodGet, "/api/v2/insights/map?cluster_id=c1&since=7d", nil))
	if len(f.got) != 1 || f.got[0] != (command.TimeWindow{Since: "7d"}) {
		t.Errorf("发给 Agent 的窗口 %+v，want 照原样 Since 7d（由现查的一侧按页面同一规则换算）", f.got)
	}
	if b.got.To.Sub(b.got.From) != 7*24*time.Hour {
		t.Errorf("交给规则的起止 %v ~ %v", b.got.From, b.got.To)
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
