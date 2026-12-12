package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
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
	logs, apm int
	detail    bool
	got       []command.TimeWindow
}

func (f *fakeInsightWindow) APMIn(_ context.Context, _ string, w command.TimeWindow, detail bool) (*model.APMWindow, error) {
	f.apm++
	f.detail = detail
	f.got = append(f.got, w)
	return &model.APMWindow{}, nil
}
func (f *fakeInsightWindow) LogsIn(_ context.Context, _ string, w command.TimeWindow) (*model.LogsWindow, error) {
	f.logs++
	f.got = append(f.got, w)
	return &model.LogsWindow{Total: 1}, nil
}

// 日志、链路、服务三页的结论：页面给的时间窗超出快照覆盖的时间（日志摘要 5 分钟、链路 15 分钟）才现查；不给时用快照
func TestInsight_FollowWindow(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		scope, query string
		logs, apm    int
		detail       bool
	}{
		"日志 6 小时": {"logs", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 1, 0, false},
		"链路 6 小时": {"traces", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 0, 1, false},
		"日志最近 15 分钟（摘要只有 5 分钟）": {"logs", "&from=2026-12-02T11:45:00Z&to=2026-12-02T12:00:00Z", 1, 0, false},
		"链路最近 15 分钟":            {"traces", "&from=2026-12-02T11:45:00Z&to=2026-12-02T12:00:00Z", 0, 0, false},
		"不给时间窗":                 {"traces", "", 0, 0, false},
		"服务列表 7 天":              {"services", "&since=7d", 0, 1, false},
		"依赖图 24 小时":             {"map", "&since=24h", 0, 1, false},
		"服务详情 1 小时（要接口统计）":      {"service", "&key=shop/api&since=1h", 0, 1, true},
		"服务列表最近 15 分钟":          {"services", "&since=15m", 0, 0, false},
		"别的页不现查":                {"infra", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 0, 0, false},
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
		if f.detail != c.detail {
			t.Errorf("%s：detail=%v", name, f.detail)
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
