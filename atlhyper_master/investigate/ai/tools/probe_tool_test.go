package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/probe"
)

// fakeProbes 探测页同一份数据：最近几次、按格的次数与失败数、认不认得这个域名
type fakeProbes struct {
	ev     *model.ProbeHostEvidence
	series *model.ProbeSeries
	known  bool
	asked  []string // 「域名 格宽 时长」
}

func (f *fakeProbes) ProbeHost(_ context.Context, _, host string) (*model.ProbeHostEvidence, error) {
	if f.ev == nil {
		return &model.ProbeHostEvidence{Host: host, Attempts: []model.ProbeAttemptView{}, Criteria: model.ProbeCriteria{Target: probe.DefaultTarget(host)}, State: model.ProbeStateUnknown}, nil
	}
	return f.ev, nil
}

func (f *fakeProbes) ProbeSeriesBetween(_ context.Context, _, host string, from, to time.Time, bucket time.Duration) (*model.ProbeSeries, error) {
	f.asked = append(f.asked, fmt.Sprintf("%s %s %s", host, bucket, to.Sub(from)))
	if f.series == nil {
		return &model.ProbeSeries{Host: host, BucketSeconds: int(bucket / time.Second), Points: []model.ProbeSeriesPoint{}}, nil
	}
	out := *f.series // 合计由服务给，与各格相加一致
	for _, p := range out.Points {
		out.Count, out.Failed, out.Unverified = out.Count+p.Count, out.Failed+p.Failed, out.Unverified+p.Unverified
	}
	return &out, nil
}

func (f *fakeProbes) ProbeHostKnown(context.Context, string, string) (bool, error) {
	return f.known, nil
}

func probeFixture() *fakeProbes {
	t0 := time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)
	at := func(d time.Duration) string { return t0.Add(d).Format(time.RFC3339) }
	return &fakeProbes{
		known: true,
		ev: &model.ProbeHostEvidence{
			Host: "shop.example.com",
			Criteria: model.ProbeCriteria{Configured: true,
				Target: probe.Target{Host: "shop.example.com", Path: "/healthz", Expect: probe.Expect2xx3xx, IntervalSeconds: 30, FailAfter: 3}},
			State: model.ProbeStateFailing, ConsecutiveFailures: 1,
			Attempts: []model.ProbeAttemptView{
				{At: at(60 * time.Second), OK: false, StatusCode: 503, Responder: &model.ProbeResponder{Server: "gw-a", ContentType: "text/html",
					ContentTypeMatch: model.ProbeContentTypeDifferent, UsualContentType: "application/json"}},
				{At: at(30 * time.Second), OK: true, StatusCode: 200},
				{At: at(0), OK: false, ErrorType: probe.ErrorTimeout},
			},
			Last: &model.ProbeLast{At: at(60 * time.Second), StatusCode: 503, PhasesMs: probe.Phases{DNS: 2, Connect: 10, TLS: 30, TTFB: 5460}, TotalMs: 5502},
		},
		series: &model.ProbeSeries{Host: "shop.example.com", BucketSeconds: 300, Points: []model.ProbeSeriesPoint{
			{At: at(0), Count: 10, Failed: 0},
			{At: at(5 * time.Minute), Count: 10, Failed: 5},
			{At: at(10 * time.Minute), Count: 10, Failed: 10},
			{At: at(15 * time.Minute), Count: 0, Failed: 0},
		}},
	}
}

func probeRegistry(p *fakeProbes) *toolkit.Registry {
	reg := toolkit.NewRegistry()
	reg.Register(probeTool(Deps{Probes: p}))
	return reg
}

// 结果：最近一次（状态码、错误类别、各阶段耗时）、最近几次、这段时间的次数与失败比例、按格的状态、探测的配置与判定口径
func TestQueryProbes_Result(t *testing.T) {
	p := probeFixture()
	out, err := execTool(context.Background(), probeRegistry(p), "c1", allowAll, "query_probes", `{"host":"shop.example.com","since":"6h"}`)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	checks := []struct {
		path []any
		want any
	}{
		{[]any{"host"}, "shop.example.com"},
		{[]any{"path"}, "/healthz"},
		{[]any{"expect"}, probe.Expect2xx3xx},
		{[]any{"failAfter"}, float64(3)},
		{[]any{"intervalSeconds"}, float64(30)},
		{[]any{"recoverSeconds"}, float64(model.ProbeRecoverSeconds)},
		{[]any{"state"}, model.ProbeStateFailing},
		{[]any{"consecutiveFailures"}, float64(1)},
		{[]any{"last", "statusCode"}, float64(503)},
		{[]any{"last", "ok"}, false},
		{[]any{"last", "phasesMs", "ttfb"}, float64(5460)},
		{[]any{"last", "totalMs"}, float64(5502)},
		{[]any{"recent", 2, "errorType"}, probe.ErrorTimeout},
		{[]any{"recent", 0, "responder", "server"}, "gw-a"},
		{[]any{"recent", 0, "responder", "contentType"}, "text/html"},
		{[]any{"recent", 0, "responder", "contentTypeMatch"}, model.ProbeContentTypeDifferent},
		{[]any{"recent", 0, "responder", "usualContentType"}, "application/json"},
		{[]any{"recent", 2, "responder"}, nil},
		{[]any{"last", "responder", "server"}, "gw-a"},
		{[]any{"recent", 1, "ok"}, true},
		{[]any{"window", "count"}, float64(30)},
		{[]any{"window", "failed"}, float64(15)},
		{[]any{"window", "successPct"}, float64(50)},
		{[]any{"window", "bucketSeconds"}, float64(300)},
		{[]any{"buckets", 0, "state"}, model.ProbeBarOK},
		{[]any{"buckets", 1, "state"}, model.ProbeBarPartial},
		{[]any{"buckets", 2, "state"}, model.ProbeBarDown},
		{[]any{"buckets", 3, "state"}, model.ProbeBarNone},
	}
	for _, c := range checks {
		if v := pathOf(got, c.path...); v != c.want {
			t.Errorf("%v：%v，want %v", c.path, v, c.want)
		}
	}
	if len(p.asked) != 1 || p.asked[0] != "shop.example.com 5m0s 6h0m0s" {
		t.Errorf("6 小时按 5 分钟一格：%v", p.asked)
	}
}

// 参数：域名必填；带路径的网址按其中的域名查；时间范围有上下限；since 与 start / end 只给一种
func TestQueryProbes_Params(t *testing.T) {
	reg := probeRegistry(probeFixture())
	for _, params := range []string{
		`{}`,
		`{"host":"bad host"}`,
		`{"host":"shop.example.com:8443"}`,
		`{"host":"shop.example.com","since":"8d"}`,
		`{"host":"shop.example.com","since":"2m"}`,
		`{"host":"shop.example.com","since":"1h","start":"2026-12-07T10:00:00+09:00","end":"2026-12-07T11:00:00+09:00"}`,
	} {
		if _, err := execTool(context.Background(), reg, "c1", allowAll, "query_probes", params); !errors.Is(err, toolkit.ErrInvalidParams) {
			t.Errorf("%s：%v", params, err)
		}
	}
	p := probeFixture()
	if _, err := execTool(context.Background(), probeRegistry(p), "c1", allowAll, "query_probes", `{"host":"https://SHOP.example.com/healthz?x=1"}`); err != nil {
		t.Fatalf("带路径的网址：%v", err)
	}
	if len(p.asked) != 1 || p.asked[0] != "shop.example.com 1m0s 1h0m0s" {
		t.Errorf("按其中的域名、默认最近 1 小时一分钟一格：%v", p.asked)
	}
}

// 集群不认得的域名：查不到；认得但这段时间没有探测结果：照常给（最近一次为空），⛔ 不当成打得开
func TestQueryProbes_UnknownAndNoData(t *testing.T) {
	unknown := &fakeProbes{}
	if _, err := execTool(context.Background(), probeRegistry(unknown), "c1", allowAll, "query_probes", `{"host":"nowhere.example.com"}`); !errors.Is(err, toolkit.ErrNotFound) {
		t.Errorf("不认得的域名：%v", err)
	}
	quiet := &fakeProbes{known: true}
	out, err := execTool(context.Background(), probeRegistry(quiet), "c1", allowAll, "query_probes", `{"host":"shop.example.com"}`)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(out), &got)
	if pathOf(got, "last") != nil || pathOf(got, "state") != model.ProbeStateUnknown || pathOf(got, "window", "successPct") != nil {
		t.Errorf("没有探测结果：%s", out)
	}
}

// 只读、要集群、与探测页和 query_slo 同一级权限（slo.read，形状档）；不在 MCP 的开放名单里
func TestQueryProbes_Access(t *testing.T) {
	reg := toolkit.NewRegistry()
	reg.Register(catalog()...)
	tool, ok := reg.Lookup("query_probes")
	if !ok {
		t.Fatal("query_probes 没注册")
	}
	slo, _ := reg.Lookup("query_slo")
	cases, sloCases := tool.Cases(), slo.Cases()
	if tool.Effect() != toolkit.EffectRead || !tool.NeedsCluster() || len(cases) != 1 ||
		cases[0].Access != sloCases[0].Access || cases[0].Access.Permission != toolkit.PermSLORead || cases[0].Access.Sensitivity != toolkit.S0Shape {
		t.Errorf("用法：%+v %s %v", cases, tool.Effect(), tool.NeedsCluster())
	}
	r, err := tool.Resolve([]byte(`{"host":"shop.example.com"}`))
	if err != nil || len(r.Refs) != 1 || r.Refs[0] != (toolkit.Ref{Kind: toolkit.RefIngress, Name: "shop.example.com"}) {
		t.Errorf("引用的对象是这个域名：%+v %v", r, err)
	}
	if target := toolkit.CallTarget(`{"host":"shop.example.com","since":"1h"}`); target != "shop.example.com" {
		t.Errorf("步骤里的对象：%q", target)
	}
}

// 没人填过检查地址、从来没打开成功过、首页回 404 的：写明不知道好不好 —— 不算失败，也不进成功比例（全是它时成功比例没有）
func TestQueryProbes_Unverified(t *testing.T) {
	read := func(points ...model.ProbeSeriesPoint) map[string]any {
		t.Helper()
		p := &fakeProbes{known: true, series: &model.ProbeSeries{Points: points}, ev: &model.ProbeHostEvidence{
			Host: "shop.example.com", State: model.ProbeStateUnverified,
			Criteria: model.ProbeCriteria{Target: probe.DefaultTarget("shop.example.com"), ClientErrorUnverified: true},
			Attempts: []model.ProbeAttemptView{{At: "2026-12-07T02:00:00Z", Path: "/", Unverified: true, StatusCode: 404}},
			Last:     &model.ProbeLast{At: "2026-12-07T02:00:00Z", StatusCode: 404},
		}}
		out, err := execTool(context.Background(), probeRegistry(p), "c1", allowAll, "query_probes", `{"host":"shop.example.com"}`)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	all := read(model.ProbeSeriesPoint{At: "2026-12-07T02:00:00Z", Count: 10, Unverified: 10})
	window, last := all["window"].(map[string]any), all["last"].(map[string]any)
	if all["state"] != model.ProbeStateUnverified || all["configured"] != false || last["unverified"] != true || last["ok"] != false {
		t.Errorf("状态与最近一次：%v", all)
	}
	if window["failed"] != float64(0) || window["unverified"] != float64(10) || window["successPct"] != nil {
		t.Errorf("全都不知道好不好时没有成功比例：%v", window)
	}
	if b := all["buckets"].([]any)[0].(map[string]any); b["state"] != model.ProbeBarUnverified {
		t.Errorf("按格的状态：%v", b)
	}
	some := read(model.ProbeSeriesPoint{At: "2026-12-07T02:00:00Z", Count: 10, Unverified: 6, Failed: 1})
	if w := some["window"].(map[string]any); w["successPct"] != float64(75) {
		t.Errorf("成功比例只算知道好坏的 4 次：%v", w)
	}
}
