package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/history"
)

var historyNow = time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

// storedHistory 从 dataFrom 起每天一格的存着的历史；skip 那几天没有数
type storedHistory struct {
	dataFrom time.Time
	skip     map[string]bool
	asked    *[]string
}

func (h storedHistory) days(from, to time.Time, each func(at time.Time, i int)) {
	i := 0
	for at := from.Truncate(24 * time.Hour); at.Before(to); at = at.Add(24 * time.Hour) {
		if !at.Before(h.dataFrom) && !h.skip[at.Format(time.DateOnly)] {
			each(at, i)
		}
		i++
	}
}

func (h storedHistory) MachineHistory(_ context.Context, clusterID, node string, from, to time.Time) (*model.NodeMetricsHistoryResponse, error) {
	*h.asked = append(*h.asked, clusterID+" "+node+" "+from.Format(time.DateOnly))
	out := &model.NodeMetricsHistoryResponse{NodeName: node, Start: from, End: to, Data: map[string][]model.TimeSeriesPoint{},
		HistorySpan: model.HistorySpan{Source: model.HistoryStored, StepSeconds: 86400, DataFrom: &h.dataFrom}}
	h.days(from, to, func(at time.Time, i int) {
		low, high := 1.0, 50.0
		if at.Format(time.DateOnly) == "2026-12-12" {
			high = 99
		}
		out.Data["cpu"] = append(out.Data["cpu"], model.TimeSeriesPoint{Timestamp: at.Format(time.RFC3339), Value: 10, Min: &low, Max: &high})
	})
	return out, nil
}

func (h storedHistory) ServiceHistory(_ context.Context, _, service string, scope apm.ServiceScope, from, to time.Time) (*model.ServiceHistory, error) {
	if service == "nobody" {
		return nil, nil
	}
	p95 := 120.0
	out := &model.ServiceHistory{Service: service, Namespace: scope.Namespace, Start: from, End: to, HistorySpan: model.HistorySpan{Source: model.HistoryStored, StepSeconds: 86400, DataFrom: &h.dataFrom}}
	h.days(from, to, func(at time.Time, i int) {
		day := 100.0
		p := model.ServiceHistoryPoint{Timestamp: at, ServiceRequestStats: model.ServiceRequestStats{Requests: 1000, P95Ms: &day}}
		if at.Format(time.DateOnly) == "2026-12-12" {
			day, p.ErrorCount = 900, 40
			p.SlowestHour = &model.SlowestHour{At: at.Add(3 * time.Hour), P95Ms: 4000, Requests: 50}
		}
		out.Points = append(out.Points, p)
		out.Total.Requests, out.Total.ErrorCount = out.Total.Requests+1000, out.Total.ErrorCount+p.ErrorCount
	})
	out.Total.P95Ms = &p95
	return out, nil
}

func historyDeps(from time.Time, skip ...string) (Deps, *[]string) {
	asked := &[]string{}
	h := storedHistory{dataFrom: from, skip: map[string]bool{}, asked: asked}
	for _, s := range skip {
		h.skip[s] = true
	}
	return Deps{History: h, Machines: fakeMachineReader{}}, asked
}

type historyAnswer struct {
	HasData         *bool                         `json:"hasData"`
	DataFrom        string                        `json:"dataFrom"`
	Per             string                        `json:"per"`
	DaysWithoutData int                           `json:"daysWithoutData"`
	Whole           map[string]map[string]float64 `json:"-"`
	Rows            []map[string]any              `json:"rows"`
	HighestDays     map[string][]map[string]any   `json:"highestDays"`
	SlowestDays     []map[string]any              `json:"slowestDays"`
	Total           map[string]any                `json:"total"`
	Note            string                        `json:"note"`
}

func answerOf(t *testing.T, raw string, err error) historyAnswer {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var out historyAnswer
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// 一个月按天、一年按周：行数有上限，最高的几天另列
func TestNodeHistory_Rows(t *testing.T) {
	d, asked := historyDeps(date(2025, 12, 1), "2026-12-20")
	raw, err := hostHistory(context.Background(), d, "c1", "node-1", "node-1", spanParams{TimeRange: "30d"}, historyNow)
	month := answerOf(t, raw, err)
	if month.Per != "day" || len(month.Rows) != 30 || month.DaysWithoutData != 1 || (*asked)[0] != "c1 node-1 2026-12-01" {
		t.Errorf("一个月：每%s一行 %d 行，没有数的 %d 天，问的 %v", month.Per, len(month.Rows), month.DaysWithoutData, *asked)
	}
	top := month.HighestDays["cpuPct"]
	if len(top) == 0 || top[0]["day"] != "2026-12-12" || top[0]["max"] != 99.0 {
		t.Errorf("最高的那天：%v", top)
	}
	raw, err = hostHistory(context.Background(), d, "c1", "node-1", "node-1", spanParams{TimeRange: "365d"}, historyNow)
	if year := answerOf(t, raw, err); year.Per != "week" || len(year.Rows) > 54 || len(year.Rows) < 52 || len(raw) > 12_000 {
		t.Errorf("一年：每%s一行 %d 行，共 %d 字", year.Per, len(year.Rows), len(raw))
	}
}

// 一格都没有：说不知道，不说没有问题；装上之后不久的写明从哪天起有数
func TestNodeHistory_NoData(t *testing.T) {
	d, _ := historyDeps(date(2026, 12, 25))
	raw, err := hostHistory(context.Background(), d, "c1", "node-1", "node-1", spanParams{Start: "2026-10-01T00:00:00Z", End: "2026-10-31T00:00:00Z"}, historyNow)
	got := answerOf(t, raw, err)
	if got.HasData == nil || *got.HasData || !strings.Contains(got.Note, "不等于没有问题") || got.DataFrom != "2026-12-25T00:00:00Z" || len(got.Rows) != 0 {
		t.Errorf("%s", raw)
	}
	raw, err = hostHistory(context.Background(), d, "c1", "node-1", "node-1", spanParams{TimeRange: "30d"}, historyNow)
	if got := answerOf(t, raw, err); got.DataFrom != "2026-12-25T00:00:00Z" || len(got.Rows) != 7 || got.DaysWithoutData != 0 {
		t.Errorf("只有几天的：%s", raw)
	}
}

// 几天合一行：平均按各天有数的小时数加权，不满一天的占得少
func TestHistoryBand_Weighted(t *testing.T) {
	if got := bandOf([]model.TimeSeriesPoint{{Value: 10}, {Value: 50, Hours: 8}}); got.Avg != 20 || got.Min != 10 || got.Max != 50 {
		t.Errorf("%+v", got)
	}
}

func TestHistorySpan_Bounds(t *testing.T) {
	for _, p := range []spanParams{{TimeRange: "400d"}, {TimeRange: "30d", Start: "2026-12-01T00:00:00Z", End: "2026-12-02T00:00:00Z"}, {TimeRange: "长"},
		{Start: "2025-10-01T00:00:00Z", End: "2025-11-01T00:00:00Z"}, {Start: "2026-12-01T00:00:00Z"}} {
		if _, _, err := p.span(historyNow); !errors.Is(err, toolkit.ErrInvalidParams) {
			t.Errorf("%+v 应报参数不对：%v", p, err)
		}
	}
	if from, to, err := (spanParams{TimeRange: "365d"}).span(historyNow); err != nil || to.Sub(from) != 365*24*time.Hour {
		t.Errorf("一年应能看：%v %v", to.Sub(from), err)
	}
}

// 服务：7 天以内照旧现查；更早的由存着的回答；只看一个接口、名单命名空间里的、没有的服务
func TestServiceHistory(t *testing.T) {
	d, _ := historyDeps(date(2026, 1, 1))
	for p, want := range map[queryServiceParams]bool{
		{TimeRange: "7d"}: false, {TimeRange: "1h"}: false, {}: false, {TimeRange: "30d"}: true, {Release: "latest", TimeRange: "30d"}: false,
		{Start: "2026-12-26T00:00:00Z", End: "2026-12-27T00:00:00Z"}: false, {Start: "2026-12-10T00:00:00Z", End: "2026-12-14T00:00:00Z"}: true,
	} {
		if got := beyondLive(p, historyNow); got != want {
			t.Errorf("%+v 由存着的回答 %v，应为 %v", p, got, want)
		}
	}
	raw, err := serviceHistory(context.Background(), d, "c1", queryServiceParams{Namespace: "shop", Name: "checkout", TimeRange: "30d"}, historyNow)
	got := answerOf(t, raw, err)
	if len(got.Rows) != 31 || got.Total["requests"] != 31000.0 || got.Total["p95Ms"] != 120.0 {
		t.Errorf("%d 行，合计 %v", len(got.Rows), got.Total)
	}
	if s := got.SlowestDays; len(s) == 0 || s[0]["day"] != "2026-12-12" || s[0]["p95Ms"] != 900.0 || s[0]["slowestHour"] == nil {
		t.Errorf("最慢的那天：%v", s)
	}
	raw, err = serviceHistory(context.Background(), d, "c1", queryServiceParams{Namespace: "shop", Name: "checkout", TimeRange: "365d"}, historyNow)
	if year := answerOf(t, raw, err); year.Per != "week" || len(year.Rows) > 54 || year.Rows[0]["p95LowMs"] == nil {
		t.Errorf("一年：%d 行 %v", len(year.Rows), year.Rows[0])
	}
	if _, err := serviceHistory(context.Background(), d, "c1", queryServiceParams{Namespace: "shop", Name: "checkout", TimeRange: "30d", Operation: "GET /"}, historyNow); !errors.Is(err, toolkit.ErrInvalidParams) || !strings.Contains(err.Error(), "7 天") {
		t.Errorf("接口只有 7 天的：%v", err)
	}
	if _, err := serviceHistory(context.Background(), d, "c1", queryServiceParams{Namespace: "shop", Name: "nobody", TimeRange: "30d"}, historyNow); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("没有的服务：%v", err)
	}
	inv := testInvocation()
	inv.Hidden.Namespaces = []string{"shop"}
	if out, err := serviceHistory(toolkit.WithInvocation(context.Background(), inv), d, "c1", queryServiceParams{Namespace: "shop", Name: "checkout", TimeRange: "30d"}, historyNow); !errors.Is(err, toolkit.ErrInvalidParams) {
		t.Errorf("名单命名空间里的与没有一样回答：%.100s %v", out, err)
	}
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// 经工具调用：给了时间才看过去的，机器按存着时的名字找；没写是哪一台要说清；说明里写着各能看多久
func TestHistory_ThroughTools(t *testing.T) {
	d, asked := historyDeps(date(2020, 1, 1))
	reg := toolkit.NewRegistry()
	reg.Register(append(append(infraTools(d), serviceTools(d)...), machineTool(d))...)
	call := func(name, params string) (string, error) {
		tool, ok := reg.Lookup(name)
		if !ok {
			t.Fatalf("没有 %s", name)
		}
		for _, want := range []string{"90 天", "365 天", "7 天", "不说成没有问题"} {
			if !strings.Contains(tool.Description(), want) {
				t.Errorf("%s 的说明里没有「%s」", name, want)
			}
		}
		return tool.Call(toolkit.WithInvocation(context.Background(), testInvocation()), "c1", allowAll, []byte(params))
	}
	for _, c := range []struct{ tool, params, node string }{
		{"query_nodes", `{"name":"node-1","time_range":"90d"}`, "node-1"},
		{"query_machines", `{"name":"nas","time_range":"90d"}`, "machine/nas"},
	} {
		*asked = nil
		if out, err := call(c.tool, c.params); err != nil || !strings.Contains(out, `"rows"`) || len(*asked) != 1 || !strings.Contains((*asked)[0], " "+c.node+" ") {
			t.Errorf("%s：%.200s %v，问的 %v", c.tool, out, err, *asked)
		}
	}
	if out, err := call("query_service", `{"namespace":"shop","name":"checkout","time_range":"90d"}`); err != nil || !strings.Contains(out, `"slowestDays"`) {
		t.Errorf("query_service：%.200s %v", out, err)
	}
	if _, err := call("query_nodes", `{"time_range":"90d"}`); !errors.Is(err, toolkit.ErrInvalidParams) || !strings.Contains(err.Error(), "name") {
		t.Errorf("没写是哪一台：%v", err)
	}
}

// 看 30 天的 SLO：存着的不满时写明只有多久；状态码分布从存着的来，不拿快照里最近 5 分钟的顶
func TestQuerySLO_LongWindow(t *testing.T) {
	src := twoBackendSLO{otel: &cluster.OTelSnapshot{}}
	hour := func(at time.Time) slo.EntryCell {
		return slo.EntryCell{At: at.Unix(), Hours: 1, Sites: []history.SiteHour{{Backend: "shop/gateway", Hosts: []string{"shop.example.com"}, Requests: 100, Errors: 7, ClientErrors: 3}}}
	}
	to := time.Now().UTC().Truncate(time.Hour)
	var cells []slo.EntryCell
	for at := to.Add(-48 * time.Hour); at.Before(to); at = at.Add(time.Hour) {
		cells = append(cells, hour(at))
	}
	page := realSLOPage{storedSLO{src, slo.NewEntryHistory(to, cells, nil)}}
	raw, err := querySLO(context.Background(), Deps{SLOView: page}, "c1", querySLOParams{Domain: "shop.example.com", Window: "30d"})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		HeldSeconds int64 `json:"heldSeconds"`
		Domains     []struct {
			InViewWindow *sloReading                 `json:"inViewWindow"`
			StatusCodes  []model.StatusCodeBreakdown `json:"statusCodes"`
		} `json:"domains"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.HeldSeconds != 48*3600 || out.Domains[0].InViewWindow == nil || out.Domains[0].InViewWindow.BadRequests != 48*7 || len(out.Domains[0].StatusCodes) != 3 {
		t.Errorf("%s", raw)
	}
}

type storedSLO struct {
	twoBackendSLO
	history *slo.EntryHistory
}

func (s storedSLO) GetSLOEntryHistory(context.Context, string) (*slo.EntryHistory, error) {
	return s.history, nil
}
