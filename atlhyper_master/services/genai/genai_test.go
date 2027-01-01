package genai

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

var t0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func row(trace, service, agent, entry string, at time.Time, rounds int, in, cache, out int64, ms float64) apm.GenAICallRow {
	return apm.GenAICallRow{TraceID: trace, SpanID: "s-" + trace, Service: service, Namespace: "ns", Agent: agent, EntrySpan: entry,
		StartedAt: at, DurationMs: ms, Rounds: rounds, Tokens: apm.GenAITokens{Input: in, CacheRead: cache, Output: out}, Models: []string{"m1"}}
}

func TestBuildUses(t *testing.T) {
	failed := row("t3", "chatbot", "", "POST /ask", t0.Add(3*time.Hour), 1, 100, 0, 10, 400)
	failed.Failed, failed.ErrorTypes = true, []string{"429"}
	list := &apm.GenAICallList{Calls: []apm.GenAICallRow{
		row("t1", "atlhyper-controller", apm.GenAIAgentInvestigate, "invoke_agent atlhyper.investigate", t0.Add(time.Hour), 3, 5000, 4000, 300, 18000),
		row("t2", "atlhyper-controller", apm.GenAIAgentInvestigate, "", t0.Add(2*time.Hour), 2, 3000, 2000, 200, 10000),
		failed,
	}}
	u := BuildUses(list, nil, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{}, time.UTC)

	if u.BucketSeconds != 3600 || len(u.Buckets) != 6 {
		t.Fatalf("6 小时按小时分桶：%d %d", u.BucketSeconds, len(u.Buckets))
	}
	if b := u.Buckets[1]; b.CacheRead != 4000 || b.InputNew != 1000 || b.Output != 300 || b.Calls != 1 || b.Failed != 0 {
		t.Errorf("输入分来自缓存与新的：%+v", b)
	}
	if first, last := u.Buckets[0], u.Buckets[3]; first.P95Ms != nil || last.P95Ms == nil || *last.P95Ms != 400 || last.Failed != 1 {
		t.Errorf("没有调用的那一桶不写耗时，失败的算在自己那一桶：%+v %+v", first, last)
	}
	s := u.Summary
	if s.P50Ms == nil || s.P95Ms == nil || *s.P50Ms >= *s.P95Ms || *s.P95Ms != 18000 {
		t.Errorf("一般与 P95：%v %v", s.P50Ms, s.P95Ms)
	}
	if s.Calls != 3 || s.Services != 2 || s.Uses != 2 || s.Errors != 1 || s.Tokens.Input != 8100 {
		t.Errorf("汇总：%+v", s)
	}
	if s.Heaviest == nil || s.Heaviest.TraceID != "t1" || s.Heaviest.Tokens != 5300 {
		t.Errorf("最重的一次：%+v", s.Heaviest)
	}
	if len(u.Items) != 2 || u.Items[1].Use.Key != apm.GenAIAgentInvestigate || u.Items[1].Calls != 2 {
		t.Fatalf("按用途，有没做完的在前：%+v", u.Items)
	}
	inv := u.Items[1]
	if inv.RoundsAvg != 2.5 || inv.TokensPerCall != 4250 || inv.P95Ms != 18000 || inv.Last.TraceID != "t2" {
		t.Errorf("调查这一行：%+v", inv)
	}
	chatbot := u.Items[0]
	if chatbot.Use.Key != "POST /ask" || chatbot.Use.Entry != "POST /ask" || chatbot.ErrorPct != 100 || chatbot.Reasons[0].Code != model.GenAIReasonRateLimited {
		t.Errorf("没有 agent 名时用最外层那一段当用途；状态码 429 归为限流：%+v", chatbot)
	}
	if len(u.ErrorReasons) != 1 || u.ErrorReasons[0].Count != 1 {
		t.Errorf("出错原因：%+v", u.ErrorReasons)
	}
	// 结论：几次没做完、多半为什么；用了多少、多慢看图，不再说一遍
	if in := u.Insight; in.Headline.Code != "aiapps.errors" || in.Headline.Params["count"] != 1 || in.Headline.Params["calls"] != 3 || in.Tone != model.ToneWarn || len(in.Detail)+len(in.Actions) != 0 {
		t.Errorf("结论：%+v", in)
	}
	// 筛选下拉不受筛选影响；按服务筛后只剩它的调用
	if len(u.Services) != 2 || u.Services[0].Name != "atlhyper-controller" || u.Services[0].Calls != 2 {
		t.Errorf("服务下拉：%+v", u.Services)
	}
	only := BuildUses(list, nil, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{Service: "chatbot"}, time.UTC)
	if only.Summary.Calls != 1 || len(only.Services) != 2 || only.Insight.Headline.Params["calls"] != 1 {
		t.Errorf("按服务筛：%+v %+v", only.Summary, only.Services)
	}
	if fine := BuildUses(list, nil, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{Service: "atlhyper-controller"}, time.UTC); fine.Insight.Headline.Code != "aiapps.ok" || fine.Insight.Tone != model.ToneOK {
		t.Errorf("都做完了：%+v", fine.Insight)
	}
	if none := BuildUses(list, nil, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{Model: "no-such-model"}, time.UTC); none.Summary.Calls != 0 || none.Summary.P95Ms != nil || none.Insight.Headline.Code != "aiapps.none" {
		t.Errorf("按模型筛到没有：%+v", none.Insight)
	}

	if short := BuildUses(list, nil, t0.Add(time.Hour), t0.Add(2*time.Hour), model.GenAIUsesFilter{}, time.UTC); short.BucketSeconds != 300 || len(short.Buckets) != 12 {
		t.Errorf("1 小时按 5 分钟：%d %d", short.BucketSeconds, len(short.Buckets))
	}
	long := BuildUses(&apm.GenAICallList{}, nil, t0, t0.Add(7*24*time.Hour), model.GenAIUsesFilter{}, time.UTC)
	if long.BucketSeconds != 86400 || len(long.Buckets) != 7 {
		t.Errorf("超过 48 小时按天：%d %d", long.BucketSeconds, len(long.Buckets))
	}
}

func TestBuildDaily(t *testing.T) {
	var rows []apm.GenAIDailyUsage
	for i := 0; i < 10; i++ {
		rows = append(rows, apm.GenAIDailyUsage{Day: t0, Service: "svc", Namespace: "ns", Agent: string(rune('a' + i)), Tokens: int64(100 - i)})
	}
	rows = append(rows, apm.GenAIDailyUsage{Day: t0.AddDate(0, 0, -30), Service: "svc", Agent: "old", Tokens: 9999})
	d := buildDaily(rows, t0.Add(5*time.Hour), time.UTC)
	if len(d.Days) != 7 || d.Days[6] != "2026-12-01" || d.Days[0] != "2026-11-25" {
		t.Fatalf("到当天为止 7 天：%v", d.Days)
	}
	if len(d.Series) != maxDailySeries+1 || d.Series[0].Use.Key != "a" || d.Series[maxDailySeries].Use.Key != otherUseKey {
		t.Fatalf("前 8 种按量排，其余合成一种：%d", len(d.Series))
	}
	if d.Series[maxDailySeries].Tokens[6] != 92+91 {
		t.Errorf("合起来的那一种：%v", d.Series[maxDailySeries].Tokens)
	}
}

func TestCallReasons(t *testing.T) {
	cases := []struct {
		failed   bool
		types    []string
		finishes []string
		want     []string
	}{
		{true, []string{"rate_limited"}, nil, []string{model.GenAIReasonRateLimited}},
		{true, []string{"503"}, nil, []string{model.GenAIReasonProviderError}},
		{true, nil, nil, []string{model.GenAIReasonOther}},
		{false, nil, []string{"length"}, []string{model.GenAIReasonTruncated}},
		{false, []string{"rate_limited"}, []string{"stop"}, []string{}},
		{true, []string{"invalid_params", "incomplete"}, []string{"content_filter"}, []string{model.GenAIReasonNetwork, model.GenAIReasonRefused, model.GenAIReasonTool}},
	}
	for _, c := range cases {
		if got := callReasons(c.failed, c.types, c.finishes); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v %v %v → %v，期望 %v", c.failed, c.types, c.finishes, got, c.want)
		}
	}
}

func span(id, parent, op, name string, startMs, durMs float64) apm.GenAISpan {
	return apm.GenAISpan{SpanID: id, ParentSpanID: parent, Operation: op, Name: name,
		StartedAt: t0.Add(time.Duration(startMs * float64(time.Millisecond))), DurationMs: durMs}
}

func callSpans() *apm.GenAICallSpans {
	agent := span("a", "http", apm.GenAIOpInvokeAgent, "invoke_agent x", 0, 10000)
	agent.Agent, agent.IncidentID = apm.GenAIAgentIncidentAnalysis, "inc-7"
	c1 := span("c1", "a", apm.GenAIOpChat, "chat m", 100, 2000)
	firstMs := 420.0
	c1.FirstChunkMs = &firstMs
	c1.Model, c1.Tokens, c1.FinishReasons = "m", apm.GenAITokens{Input: 1000, CacheRead: 800, Output: 50}, []string{"tool_calls"}
	tool := span("t1", "a", apm.GenAIOpExecuteTool, "execute_tool look", 2200, 500)
	tool.ToolName = "look"
	inner := span("h1", "t1", "", "GET /api", 2300, 300)
	c2 := span("c2", "a", apm.GenAIOpChat, "chat m", 2800, 7000)
	c2.Model, c2.Tokens, c2.FinishReasons = "m", apm.GenAITokens{Input: 2000, CacheRead: 1500, Output: 400}, []string{"stop"}
	return &apm.GenAICallSpans{TraceID: "tr", Service: "atlhyper-controller", Namespace: "atlhyper", Spans: []apm.GenAISpan{c2, agent, c1, tool, inner}}
}

func TestBuildCall(t *testing.T) {
	history := []apm.GenAICallRow{
		row("h1", "atlhyper-controller", apm.GenAIAgentIncidentAnalysis, "", t0.Add(-time.Hour), 4, 3000, 0, 100, 8000),
		row("h2", "atlhyper-controller", apm.GenAIAgentIncidentAnalysis, "", t0.Add(-2*time.Hour), 2, 1000, 0, 100, 4000),
		row("h3", "atlhyper-controller", apm.GenAIAgentInvestigate, "", t0.Add(-time.Hour), 9, 9000, 0, 0, 1),
		row("tr", "atlhyper-controller", apm.GenAIAgentIncidentAnalysis, "", t0, 2, 3000, 0, 450, 10000),
	}
	history[0].Namespace, history[1].Namespace, history[2].Namespace, history[3].Namespace = "atlhyper", "atlhyper", "atlhyper", "atlhyper"
	c, err := BuildCall(callSpans(), "a", history)
	if err != nil {
		t.Fatal(err)
	}
	if c.Use.Key != apm.GenAIAgentIncidentAnalysis || c.Rounds != 2 || c.Tools != 1 || c.Tokens.Input != 3000 || c.Tokens.CacheRead != 2300 {
		t.Errorf("用途与合计（只加问模型的段）：%+v", c)
	}
	if c.DurationMs != 10000 || c.WaitingModelMs != 9000 {
		t.Errorf("耗时：%v 等模型 %v", c.DurationMs, c.WaitingModelMs)
	}
	if len(c.Steps) != 5 || c.Steps[0].Kind != model.GenAIStepAgent || c.Steps[0].Depth != 0 {
		t.Fatalf("步骤按开始时间：%+v", c.Steps)
	}
	if s := c.Steps[1]; s.Kind != model.GenAIStepChat || s.Round != 1 || s.Depth != 1 || s.StartPct != 1 || s.WidthPct != 20 || s.FinishReason != "tool_calls" ||
		s.FirstTokenMs == nil || *s.FirstTokenMs != 420 {
		t.Errorf("第一轮（带首个 token 时间）：%+v", s)
	}
	if c.Steps[4].FirstTokenMs != nil || c.IncidentID != "inc-7" {
		t.Errorf("没记首块的轮为 null；事件编号取自 invoke_agent 段：%+v %q", c.Steps[4], c.IncidentID)
	}
	if s := c.Steps[2]; s.Kind != model.GenAIStepTool || s.Name != "look" {
		t.Errorf("工具用工具名：%+v", s)
	}
	if s := c.Steps[3]; s.Kind != model.GenAIStepCall || s.Depth != 2 {
		t.Errorf("工具里发出的请求：%+v", s)
	}
	if c.LongestRound == nil || c.LongestRound.Round != 2 || len(c.PerRound) != 2 || c.PerRound[1].Tokens != 2400 {
		t.Errorf("最长的一轮与每轮 token：%+v %+v", c.LongestRound, c.PerRound)
	}
	if c.Usual == nil || c.Usual.Basis != 2 || c.Usual.Rounds != 3 || c.Usual.DurationMs != 6000 || c.Usual.RoundsDiff != -1 {
		t.Errorf("平时只看同一用途、不含这一次：%+v", c.Usual)
	}

	if _, err := BuildCall(&apm.GenAICallSpans{Spans: []apm.GenAISpan{span("x", "", "", "GET /", 0, 1)}}, "x", nil); !errors.Is(err, ErrCallNotFound) {
		t.Errorf("没问过模型：%v", err)
	}
}

func TestBuildContent(t *testing.T) {
	cs := callSpans()
	c, _ := BuildContent(cs)
	if c.Captured || len(c.Steps) != 0 {
		t.Errorf("没采集时不给步骤：%+v", c)
	}
	cs.ContentCaptured = true
	cs.Spans[0].OutputMessages = "最后的回答"
	c, _ = BuildContent(cs)
	if !c.Captured || len(c.Steps) != 2 || c.Steps[1].Round != 2 || c.Steps[1].OutputMessages != "最后的回答" {
		t.Errorf("每一轮的内容，轮次与步骤一致：%+v", c.Steps)
	}
}

type fakeSource struct {
	mu  sync.Mutex
	got []command.QueryTracesParams
	ttl []time.Duration
	out map[string]any
	// cost 每条查询要多久
	cost time.Duration
}

// asked 查过的这一种（汇总要的几样一起发，先后不定）
func (f *fakeSource) asked(sub string) (out []command.QueryTracesParams) {
	for _, p := range f.got {
		if p.SubAction == sub {
			out = append(out, p)
		}
	}
	return out
}

func (f *fakeSource) Run(_ context.Context, _, action string, q command.QueryParams, ttl time.Duration) (json.RawMessage, error) {
	p := q.(command.QueryTracesParams)
	if action != command.ActionQueryTraces || p.Validate() != nil {
		return nil, errors.New("bad query")
	}
	f.mu.Lock()
	f.got, f.ttl = append(f.got, p), append(f.ttl, ttl)
	f.mu.Unlock()
	time.Sleep(f.cost)
	return json.Marshal(f.out[p.SubAction])
}

func TestService(t *testing.T) {
	src := &fakeSource{out: map[string]any{
		command.TraceGenAICalls: apm.GenAICallList{Calls: []apm.GenAICallRow{row("t1", "svc", "", "POST /a", t0, 1, 10, 0, 1, 5), row("t2", "svc", "", "POST /b", t0, 1, 10, 0, 1, 5)}},
		command.TraceGenAIUses:  []apm.GenAIDailyUsage{},
		command.TraceGenAICall:  callSpans(),
	}}
	s := NewGenAIService(src)
	ctx := context.Background()
	if _, err := s.Uses(ctx, "c1", t0, t0.Add(time.Hour), model.GenAIUsesFilter{}, nil); err != nil || len(src.got) != 2 || src.asked(command.TraceGenAIUses)[0].StartTime != "2026-11-25T00:00:00Z" {
		t.Fatalf("汇总查两样，7 天从 6 天前零点起：%v %+v", err, src.got)
	}
	list, err := s.Calls(ctx, "c1", t0, t0.Add(time.Hour), model.GenAICallsFilter{Service: "svc", Use: "POST /b"}, 0)
	if err != nil || len(list.Items) != 1 || list.Items[0].TraceID != "t2" {
		t.Fatalf("按用途键筛：%+v %v", list, err)
	}
	if _, err := s.Call(ctx, "c1", "tr", "a", "atlhyper-controller"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Content(ctx, "c1", "tr", "atlhyper-controller"); err == nil && src.ttl[len(src.ttl)-1] != 0 {
		t.Error("内容不缓存")
	}
}

// 汇总要的两样一起查：等的是慢的那一条，不是两条加起来
func TestUses_Parallel(t *testing.T) {
	src := &fakeSource{cost: 60 * time.Millisecond, out: map[string]any{command.TraceGenAICalls: apm.GenAICallList{}, command.TraceGenAIUses: []apm.GenAIDailyUsage{}}}
	start := time.Now()
	if _, err := NewGenAIService(src).Uses(context.Background(), "c1", t0, t0.Add(time.Hour), model.GenAIUsesFilter{}, nil); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 110*time.Millisecond {
		t.Errorf("每条 60 毫秒，两条用了 %v", took)
	}
}

// 「最近 7 天每天」按看的人的时区切天：7 天从那个时区 6 天前的零点起，Agent 按同一时区切，日期标签也是那个时区的
func TestUses_DailyByViewerTimeZone(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("没有时区库")
	}
	src := &fakeSource{out: map[string]any{
		command.TraceGenAICalls: apm.GenAICallList{},
		command.TraceGenAIUses:  []apm.GenAIDailyUsage{{Day: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Service: "svc", Namespace: "ns", Tokens: 5}},
	}}
	// 东京 12-01 08:30 = UTC 11-30 23:30：UTC 还在 11-30，东京已是 12-01
	to := time.Date(2026, 11, 30, 23, 30, 0, 0, time.UTC)
	out, err := NewGenAIService(src).Uses(context.Background(), "c1", to.Add(-time.Hour), to, model.GenAIUsesFilter{}, tokyo)
	if err != nil {
		t.Fatal(err)
	}
	daily := src.asked(command.TraceGenAIUses)[0]
	if daily.StartTime != "2026-11-24T15:00:00Z" || daily.TZ != "Asia/Tokyo" {
		t.Errorf("7 天从东京 11-25 零点起、按东京切天：%+v", daily)
	}
	if out.Daily.Days[6] != "2026-12-01" || out.Daily.Days[0] != "2026-11-25" || out.Daily.TZ != "Asia/Tokyo" {
		t.Errorf("日期标签按东京：%v %q", out.Daily.Days, out.Daily.TZ)
	}
	if len(out.Daily.Series) != 1 || out.Daily.Series[0].Tokens[6] != 5 {
		t.Errorf("东京 12-01 那一天：%+v", out.Daily.Series)
	}
}

// 两个命名空间里同名的服务：下拉各一项（带命名空间），按命名空间 + 服务筛只算那一个（每天的图也是）
func TestBuildUses_NamespaceFilter(t *testing.T) {
	a := row("t1", "worker", "", "POST /a", t0.Add(time.Hour), 1, 100, 0, 10, 100)
	b1 := row("t2", "worker", "", "POST /b", t0.Add(2*time.Hour), 1, 200, 0, 20, 100)
	b2 := row("t3", "worker", "", "POST /b", t0.Add(3*time.Hour), 1, 300, 0, 30, 100)
	a.Namespace, b1.Namespace, b2.Namespace = "team-a", "team-b", "team-b"
	list := &apm.GenAICallList{Calls: []apm.GenAICallRow{a, b1, b2}}
	daily := []apm.GenAIDailyUsage{
		{Day: t0, Service: "worker", Namespace: "team-a", EntrySpan: "POST /a", Calls: 1, Tokens: 110},
		{Day: t0, Service: "worker", Namespace: "team-b", EntrySpan: "POST /b", Calls: 2, Tokens: 550},
	}
	u := BuildUses(list, daily, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{}, time.UTC)
	if len(u.Services) != 2 || u.Services[0] != (model.GenAIFilterOption{Name: "worker", Namespace: "team-b", Calls: 2, DistinguishBy: model.DistinguishNamespace}) || u.Services[1].Namespace != "team-a" {
		t.Fatalf("同名服务按命名空间分开：%+v", u.Services)
	}
	only := BuildUses(list, daily, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{Namespace: "team-a", Service: "worker"}, time.UTC)
	if only.Summary.Calls != 1 || len(only.Daily.Series) != 1 || only.Daily.Series[0].Use.Namespace != "team-a" {
		t.Errorf("只看 team-a/worker：%+v %+v", only.Summary, only.Daily.Series)
	}
}

// 最近的调用按模型、命名空间筛（与汇总同一套条件）
func TestBuildCallList_Filters(t *testing.T) {
	a := row("t1", "worker", "", "POST /a", t0.Add(time.Hour), 1, 100, 0, 10, 100)
	b := row("t2", "worker", "", "POST /b", t0.Add(2*time.Hour), 1, 200, 0, 20, 100)
	a.Namespace, b.Namespace, b.Models = "team-a", "team-b", []string{"m2"}
	rows := &apm.GenAICallList{Calls: []apm.GenAICallRow{b, a}}
	ids := func(l *model.GenAICallList) []string {
		out := []string{}
		for _, it := range l.Items {
			out = append(out, it.TraceID)
		}
		return out
	}
	if got := ids(BuildCallList(rows, model.GenAICallsFilter{Model: "m2"}, 50)); !reflect.DeepEqual(got, []string{"t2"}) {
		t.Errorf("按模型：%v", got)
	}
	if got := ids(BuildCallList(rows, model.GenAICallsFilter{Namespace: "team-a"}, 50)); !reflect.DeepEqual(got, []string{"t1"}) {
		t.Errorf("按命名空间：%v", got)
	}
	if got := ids(BuildCallList(rows, model.GenAICallsFilter{Use: "POST /b"}, 50)); !reflect.DeepEqual(got, []string{"t2"}) {
		t.Errorf("按用途：%v", got)
	}
}

// 最近 7 天整个集群都没有大模型段：没接入（带原因）；7 天里有、只是这段时间没有：接入了、只是没调用
func TestBuildUses_Instrumented(t *testing.T) {
	none := BuildUses(&apm.GenAICallList{}, nil, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{}, time.UTC)
	if none.Instrumented || none.Reason != model.GenAINoSpans || none.Insight.Headline.Code != "aiapps.not_instrumented" {
		t.Errorf("没接入：%v %q %s", none.Instrumented, none.Reason, none.Insight.Headline.Code)
	}
	daily := []apm.GenAIDailyUsage{{Day: t0.AddDate(0, 0, -2), Service: "chatbot", Namespace: "ns", EntrySpan: "POST /ask", Calls: 1, Tokens: 10}}
	quiet := BuildUses(&apm.GenAICallList{}, daily, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{}, time.UTC)
	if !quiet.Instrumented || quiet.Reason != "" || quiet.Insight.Headline.Code != "aiapps.none" {
		t.Errorf("接入了、这段时间没调用：%v %q %s", quiet.Instrumented, quiet.Reason, quiet.Insight.Headline.Code)
	}
	if len(quiet.Insight.Detail)+len(quiet.Insight.Actions) != 0 {
		t.Errorf("旧版 Station 没给最后一次：不说是什么时候，%+v", quiet.Insight)
	}
	// 最近一次：几天、几种用途里最晚的那一次，点得过去；筛了服务时只看它的
	at := func(h int) *apm.GenAILastCall {
		return &apm.GenAILastCall{At: t0.Add(-time.Duration(h) * time.Hour), TraceID: "t" + strconv.Itoa(h), SpanID: "s"}
	}
	daily = []apm.GenAIDailyUsage{
		{Day: t0.AddDate(0, 0, -2), Service: "chatbot", Namespace: "ns", EntrySpan: "POST /ask", Calls: 1, Last: at(40)},
		{Day: t0.AddDate(0, 0, -1), Service: "digest", Namespace: "ns", Agent: "digest.daily", Calls: 1, Last: at(20)},
		{Day: t0.AddDate(0, 0, -1), Service: "chatbot", Namespace: "ns", EntrySpan: "POST /ask", Calls: 1, Last: at(30)},
	}
	for service, want := range map[string]string{"": "digest/t20/s", "chatbot": "chatbot/t30/s"} {
		in := BuildUses(&apm.GenAICallList{}, daily, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{Service: service}, time.UTC).Insight
		if len(in.Detail) != 1 || in.Detail[0].Code != "aiapps.last" || len(in.Actions) != 1 || in.Actions[0].Target.Ref != want {
			t.Errorf("最近一次（筛 %q）：%+v，应当是 %s", service, in, want)
		}
	}
	list := &apm.GenAICallList{Calls: []apm.GenAICallRow{row("t1", "chatbot", "", "POST /ask", t0.Add(time.Hour), 1, 10, 0, 1, 10)}}
	if busy := BuildUses(list, nil, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{}, time.UTC); !busy.Instrumented || busy.Reason != "" {
		t.Errorf("这段时间有调用：%v %q", busy.Instrumented, busy.Reason)
	}
}

// 「平时」只取同一用途的调用：这一次的段先认出用途，再按服务、命名空间、用途去查，最多取够算平时的那几次
func TestCall_HistoryOfSameUse(t *testing.T) {
	h1 := row("h1", "atlhyper-controller", apm.GenAIAgentIncidentAnalysis, "", t0.Add(-time.Hour), 4, 3000, 0, 100, 8000)
	h1.Namespace = "atlhyper"
	src := &fakeSource{out: map[string]any{
		command.TraceGenAICall:  callSpans(),
		command.TraceGenAICalls: apm.GenAICallList{Calls: []apm.GenAICallRow{h1}},
	}}
	c, err := NewGenAIService(src).Call(context.Background(), "c1", "tr", "a", "atlhyper-controller")
	if err != nil {
		t.Fatal(err)
	}
	h := src.got[len(src.got)-1]
	if h.SubAction != command.TraceGenAICalls || h.Service != "atlhyper-controller" || h.Namespace != "atlhyper" || h.Agent != apm.GenAIAgentIncidentAnalysis || h.Entry != "" || h.Limit != usualBasis+1 {
		t.Errorf("按同一用途查平时：%+v", h)
	}
	if c.Usual == nil || c.Usual.Basis != 1 {
		t.Errorf("平时：%+v", c.Usual)
	}
}

// 并行问模型（几段时间重叠）时，「等模型」按墙上时间算：重叠的那段只算一次，不会比整次调用还长
func TestBuildCall_WaitingModelIsWallClock(t *testing.T) {
	agent := span("a", "", apm.GenAIOpInvokeAgent, "invoke_agent x", 0, 6750)
	c1 := span("c1", "a", apm.GenAIOpChat, "chat m", 0, 6700)
	c2 := span("c2", "a", apm.GenAIOpChat, "chat m", 50, 6700)
	c3 := span("c3", "a", apm.GenAIOpChat, "chat m", 100, 100) // 落在前两段里面
	cs := &apm.GenAICallSpans{TraceID: "tr", Service: "svc", Namespace: "ns", Spans: []apm.GenAISpan{agent, c1, c2, c3}}
	c, err := BuildCall(cs, "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.DurationMs != 6750 || c.WaitingModelMs != 6750 {
		t.Errorf("耗时 %v、等模型 %v：重叠的段只算一次", c.DurationMs, c.WaitingModelMs)
	}
	if c.WaitingModelMs > c.DurationMs {
		t.Errorf("等模型 %v 不能比整次调用 %v 长", c.WaitingModelMs, c.DurationMs)
	}
	// 两段之间有空当时，空当不算
	gap := &apm.GenAICallSpans{TraceID: "tr", Service: "svc", Namespace: "ns", Spans: []apm.GenAISpan{
		span("a", "", apm.GenAIOpInvokeAgent, "invoke_agent x", 0, 5000),
		span("c1", "a", apm.GenAIOpChat, "chat m", 0, 1000),
		span("c2", "a", apm.GenAIOpChat, "chat m", 3000, 1500),
	}}
	if c, err := BuildCall(gap, "a", nil); err != nil || c.WaitingModelMs != 2500 {
		t.Errorf("有空当：%v %v", c, err)
	}
}
