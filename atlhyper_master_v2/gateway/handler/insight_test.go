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
		Actions: []model.InsightAction{{Code: "view_capacity", Target: model.InsightTarget{Kind: "capacity"}}}}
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

type fakeInsightWindow struct{ logs, apm int }

func (f *fakeInsightWindow) APMAt(context.Context, string, time.Time, time.Time) (*model.APMWindow, error) {
	f.apm++
	return &model.APMWindow{}, nil
}
func (f *fakeInsightWindow) LogsAt(context.Context, string, time.Time, time.Time) (*model.LogsWindow, error) {
	f.logs++
	return &model.LogsWindow{Total: 1}, nil
}

// 日志 / 链路的结论：页面给了「最近 15 分钟」以外的时间窗才现查；不给或就是最近 15 分钟时用快照
func TestInsight_LogsTracesFollowWindow(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		scope, query string
		logs, apm    int
	}{
		"日志 6 小时":  {"logs", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 1, 0},
		"链路 6 小时":  {"traces", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 0, 1},
		"最近 15 分钟": {"logs", "&from=2026-12-02T11:45:00Z&to=2026-12-02T12:00:00Z", 0, 0},
		"不给时间窗":    {"traces", "", 0, 0},
		"别的页不现查":   {"infra", "&from=2026-12-02T06:00:00Z&to=2026-12-02T12:00:00Z", 0, 0},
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
	}
}
