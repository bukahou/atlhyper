package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

var mapParts = apmwindow.Parts{Topology: true}

// 依赖图页一起发的两个请求（图、那句结论）与别的模块要的是同一份：页面写起止带毫秒、结论不带，也只查一次
func TestMapPage_OneSetOfQueries(t *testing.T) {
	for name, c := range map[string]struct {
		page    string
		insight command.TimeWindow
	}{
		"最近一段":    {"time_range=1h", command.TimeWindow{Since: "1h"}},
		"指定起止":    {"start_time=2026-12-20T01:00:00.000Z&end_time=2026-12-20T02:00:00.000Z", command.TimeWindow{StartTime: "2026-12-20T01:00:00Z", EndTime: "2026-12-20T02:00:00Z"}},
		"起止带别的时区": {"start_time=2026-12-20T10:00:00%2B09:00&end_time=2026-12-20T11:00:00%2B09:00", command.TimeWindow{StartTime: "2026-12-20T01:00:00Z", EndTime: "2026-12-20T02:00:00Z"}},
	} {
		ops := &paramsOps{}
		h := NewObserveHandler(ops, nil)
		shared := agentquery.NewAgentQueryRunner(ops)
		h.ShareQueries(shared)
		if _, err := h.FetchAPMWindow(httptest.NewRequest(http.MethodGet, "/x?"+c.page, nil), "c1", handler.APMRequest{Parts: mapParts}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.APMIn(context.Background(), "c1", c.insight, mapParts); err != nil {
			t.Fatal(err)
		}
		w, ttl, _ := apmwindow.Window("", c.insight.StartTime, c.insight.EndTime) // 别的模块（故障链、告警条件等）
		if c.insight.Since != "" {
			w, ttl, _ = apmwindow.Window(c.insight.Since, "", "")
		}
		if _, err := apmwindow.Services(context.Background(), shared, "c1", *w, ttl); err != nil {
			t.Fatal(err)
		}
		if len(ops.sent) != 2 {
			t.Errorf("%s：发了 %d 条，应只有服务统计与拓扑各一条：%v", name, len(ops.sent), ops.sent)
		}
	}
}

// 共用一小段时间内查过的结果时，写的起止是那次查的时刻，不是现在
func TestWindowEndsWhenQueried(t *testing.T) {
	ops := &paramsOps{}
	h := NewObserveHandler(ops, nil)
	get := func() model.DataWindow {
		win, err := h.FetchAPMWindow(httptest.NewRequest(http.MethodGet, "/x?time_range=24h", nil), "c1", handler.APMRequest{Series: true})
		if err != nil {
			t.Fatal(err)
		}
		return *win.Range
	}
	histogram := func() model.DataWindow {
		req := httptest.NewRequest(http.MethodGet, "/x?cluster_id=c1&since=24h", nil)
		rec := httptest.NewRecorder()
		h.LogsHistogram(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{})))
		var out struct {
			Data struct{ Window model.DataWindow }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Data.Window
	}
	first, firstLogs := get(), histogram()
	time.Sleep(1100 * time.Millisecond) // 起止精确到秒
	if again := get(); !again.To.Equal(first.To) || again.Minutes != 24*60 {
		t.Errorf("服务：同一份结果写成 %v，查的时刻是 %v", again.To, first.To)
	}
	if again := histogram(); !again.To.Equal(firstLogs.To) {
		t.Errorf("日志柱图：同一份结果写成 %v，查的时刻是 %v", again.To, firstLogs.To)
	}
	if len(ops.sent) != 3 {
		t.Errorf("应共用：发了 %d 条", len(ops.sent))
	}
}

// 指定的一段已经过去、数据到齐了：结果不再变，多留一会儿；终点就在刚才的照 30 秒
func TestWindowTTL_SettledRangeKeptLonger(t *testing.T) {
	at := func(ago time.Duration) string { return time.Now().Add(-ago).UTC().Format(time.RFC3339Nano) }
	_, live, _ := apmwindow.Window("", at(time.Hour), at(time.Second))
	_, settled, _ := apmwindow.Window("", at(3*time.Hour), at(2*time.Hour))
	if live != 30*time.Second || settled != 10*time.Minute {
		t.Errorf("还在进行的 %v，已经过去的 %v", live, settled)
	}
}

// slowOps 每条查询等到要的几条都来了才答（最多等 5 秒），记下最多同时几条。
// 比「是不是同时在跑」、不比用了多少毫秒：机器慢的时候每一步都慢
type slowOps struct {
	paramsOps
	want    int32
	running atomic.Int32
	peak    atomic.Int32
}

func (o *slowOps) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, d time.Duration) (*command.Result, error) {
	n := o.running.Add(1)
	defer o.running.Add(-1)
	for p := o.peak.Load(); n > p && !o.peak.CompareAndSwap(p, n); p = o.peak.Load() {
	}
	for deadline := time.Now().Add(5 * time.Second); o.peak.Load() < o.want && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	return o.paramsOps.ExecuteCommandSync(ctx, req, d)
}

// 服务详情要的四样（统计、拓扑、接口、曲线）一起查，不是一样查完再查下一样
func TestFetchAPMWindow_QueriesTogether(t *testing.T) {
	ops := &slowOps{want: 4}
	h := NewObserveHandler(ops, nil)
	if _, err := h.FetchAPMWindow(httptest.NewRequest(http.MethodGet, "/x?time_range=6h", nil), "c1", handler.APMRequest{Parts: allParts, Series: true, Service: "api", Namespace: "shop"}); err != nil {
		t.Fatal(err)
	}
	if ops.peak.Load() != 4 || len(ops.sent) != 4 {
		t.Errorf("4 条查询最多同时 %d 条，发了 %v", ops.peak.Load(), subActions(slices.Clone(ops.sent)))
	}
}
