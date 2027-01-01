package hourstats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

func totalOf(services []apm.APMService) (n int64) {
	for _, s := range services {
		n += s.SpanCount
	}
	return n
}

// requestsIn 造的数据里最近 7 天有多少个请求
func (w *world) requestsIn(now time.Time) (n int64) {
	to := now.Truncate(anchorStep)
	for _, f := range w.spans {
		if !f.client && !f.at.Before(to.Add(-7*24*time.Hour)) && f.at.Before(to) {
			n++
		}
	}
	return n
}

func isDirect(t *testing.T, s *Service, p command.QueryTracesParams) bool {
	t.Helper()
	res, err := s.ExecuteCommandSync(context.Background(), &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionQueryTraces, Source: command.SourceWeb, Params: p.ToParams()}, time.Second)
	if err != nil || !res.Success {
		t.Fatalf("%v %+v", err, res)
	}
	return res.Output == `"`+directAnswer+`"`
}

// 后台备数据：一次一条、每条不超过 3 小时、标明没有人在等；从最近的往前。备齐之后同样的数据不再查
func TestFill_OneAtATime(t *testing.T) {
	w := newWorld(testNow.Add(-7*24*time.Hour), testNow, 4)
	s := newService(t, openDB(t), w, testNow)
	steps := fillAll(t, s)
	var last time.Time
	hours := 0
	for _, r := range w.take() {
		var p command.HourStatsParams
		if err := command.ParseParams(r.Params, &p); err != nil || !p.Background || len(p.Ranges) != 1 || r.Source != command.SourceWeb {
			t.Fatalf("后台的查询：%v", r.Params)
		}
		if len(p.Parts) == 1 && p.Parts[0] == apm.HourPartCounts {
			last = time.Time{}
			continue
		}
		if g := p.Ranges[0]; g.To.Sub(g.From) > fillChunk*time.Hour || !last.IsZero() && g.To.After(last) {
			t.Errorf("一条 %v–%v，上一条从 %v 开始", g.From, g.To, last)
		} else {
			last = g.From
			hours += int(g.To.Sub(g.From).Hours())
		}
	}
	if w.most != 1 {
		t.Errorf("同时发了 %d 条", w.most)
	}
	if hours != 2*168 && hours != 2*169 {
		t.Errorf("备了 %d 小时", hours)
	}
	t.Logf("7 天备齐：%d 条", steps)
	fillAll(t, s)
	if got := w.take(); len(got) != 0 {
		t.Errorf("备齐之后又查了 %d 条", len(got))
	}
}

// 有人在等查询时后台先让着
func TestFill_YieldsToPages(t *testing.T) {
	w := newWorld(testNow.Add(-24*time.Hour), testNow, 4)
	s := newService(t, openDB(t), w, testNow)
	s.asking.Add(1)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	s.fillOnce(ctx)
	if got := w.take(); len(got) != 0 {
		t.Errorf("页面在等时后台发了 %d 条", len(got))
	}
	s.asking.Add(-1)
	if rest := s.fillOnce(context.Background()); len(w.take()) != 1 || rest < minRest {
		t.Errorf("没有人在等时应做一条再歇至少 %v，歇了 %v", minRest, rest)
	}
}

// 主控停过、Agent 断线过：缺的几小时现查补上，数不变；缺得太多时整段现查；回来之后从最近的补起
func TestAnswers_MissingHours(t *testing.T) {
	w := newWorld(testNow.Add(-8*24*time.Hour), testNow, 4)
	db := openDB(t)
	fillAll(t, newService(t, db, w, testNow.Add(-4*time.Hour)))
	s := newService(t, db, w, testNow)
	if got, want := totalOf(ask[[]apm.APMService](t, s, traces(command.TraceListServices))), w.requestsIn(testNow); got != want {
		t.Errorf("最近 4 小时没有备：%d，应为 %d", got, want)
	}
	early := newService(t, openDB(t), w, testNow.Add(-20*time.Hour))
	fillAll(t, early)
	early.now = func() time.Time { return testNow }
	if !isDirect(t, early, traces(command.TraceListServices)) {
		t.Error("缺了 20 小时应整段现查")
	}
	early.fillCluster(context.Background(), "c1") // 核对
	w.take()
	early.fillCluster(context.Background(), "c1")
	var p command.HourStatsParams
	if got := w.take(); len(got) != 1 || command.ParseParams(got[0].Params, &p) != nil || !p.Ranges[0].To.Equal(testNow.Truncate(time.Hour)) {
		t.Errorf("应从最近的补起：%+v", p)
	}
	fillAll(t, early)
	if got, want := totalOf(ask[[]apm.APMService](t, early, traces(command.TraceListServices))), w.requestsIn(testNow); got != want {
		t.Errorf("补齐之后：%d，应为 %d", got, want)
	}
}

// 晚到的数据、过了保留期的数据：下一次核对时按个数认出来，那几个小时重新算（过期的只重算接口与调用，服务的留着原来的）
func TestFill_RecountsChangedHours(t *testing.T) {
	w := newWorld(testNow.Add(-7*24*time.Hour), testNow, 4)
	s := newService(t, openDB(t), w, testNow)
	fillAll(t, s)
	late := testNow.Add(-30 * time.Hour)
	w.spans = append(w.spans, fakeSpan{at: late, service: "checkout", ns: "shop", op: "POST /pay", durNs: 5e6})
	kept := w.spans[:0:0]
	gone := testNow.Add(-6 * 24 * time.Hour)
	before := w.requestsIn(testNow.Add(checkEvery))
	for _, f := range w.spans { // 最前面不满一小时的那一段是现查的：ClickHouse 里过期了就没有
		if from := testNow.Add(checkEvery - 7*24*time.Hour).Truncate(anchorStep); !f.client && !f.at.Before(from) && f.at.Before(ceilHour(from)) {
			before--
		}
	}
	for _, f := range w.spans {
		if f.at.After(gone) {
			kept = append(kept, f)
		}
	}
	w.spans = kept
	w.take()
	now := testNow.Add(checkEvery)
	s.now = func() time.Time { return now }
	fillAll(t, s)
	refilled := 0
	for _, r := range w.take() {
		if len(r.Params["parts"].([]any)) > 1 && r.Action == command.ActionQueryTraces {
			refilled++
		}
	}
	if refilled != 3 { // 新定下来的一小时、晚到的那一小时、保留期切在中间的那一小时
		t.Errorf("重新备了 %d 条", refilled)
	}
	if got := totalOf(ask[[]apm.APMService](t, s, traces(command.TraceListServices))); got != before {
		t.Errorf("重新算之后服务的请求 %d，应为 %d", got, before)
	}
	var calls int64
	for _, o := range ask[[]apm.OperationStats](t, s, traces(command.TraceListOperations)) {
		calls += int64(o.SpanCount)
	}
	if want := w.requestsIn(now); calls != want || want >= before {
		t.Errorf("重新算之后接口的请求 %d，应为 %d", calls, want)
	}
}

// 旧版 Agent 不认按小时的查询：照旧整段现查，十分钟里不再问它；换成新版后自己接上
func TestOldAgent(t *testing.T) {
	w := newWorld(testNow.Add(-7*24*time.Hour), testNow, 4)
	w.refuse = command.CodeInvalidParams
	now := testNow
	s := newService(t, openDB(t), w, testNow)
	s.now = func() time.Time { return now }
	if s.fillCluster(context.Background(), "c1"); s.fillCluster(context.Background(), "c1") {
		t.Error("Agent 说不认之后又问了")
	}
	if !isDirect(t, s, traces(command.TraceTopology)) {
		t.Error("旧版 Agent 应整段现查")
	}
	if got := names(w.take()); got != "query_traces.get_topology query_traces.hour_stats" {
		t.Errorf("问了：%s", got)
	}
	w.refuse = ""
	now = now.Add(unsupportedFor)
	fillAll(t, s)
	if isDirect(t, s, traces(command.TraceTopology)) {
		t.Error("换成新版之后应由各小时合")
	}
	// 备齐之后 Agent 又换回旧版：现查的那几段它不认，退回整段现查
	w.refuse = command.CodeInvalidParams
	s.live = newService(t, openDB(t), w, now).live
	now = now.Add(time.Minute)
	w.take()
	if !isDirect(t, s, traces(command.TraceTopology)) {
		t.Error("换回旧版之后应整段现查")
	}
	w.takeAfter(t, 3) // 服务、调用两份按小时的，与整段现查
	if !isDirect(t, s, traces(command.TraceTopology)) || names(w.take()) != "query_traces.get_topology" {
		t.Error("它说过不认之后十分钟里不该再问按小时的")
	}
}

// 按小时的查询出错：退回整段现查；后台隔一会儿再试，越隔越久
func TestAgentFails(t *testing.T) {
	w := newWorld(testNow.Add(-2*24*time.Hour), testNow, 4)
	now := testNow
	s := newService(t, openDB(t), w, testNow)
	s.now = func() time.Time { return now }
	fillAll(t, s)
	w.refuse = command.CodeFailed
	now = now.Add(2 * time.Hour)
	if !isDirect(t, s, traces(command.TraceListServices)) {
		t.Error("现查的那几段出错时应整段现查")
	}
	var waits []time.Duration
	for range 7 {
		if !s.fillCluster(context.Background(), "c1") {
			t.Fatal("到点了没有再试")
		}
		wait := s.fill.clusters["c1"].pauses[groupRequests].retryAt.Sub(now)
		waits = append(waits, wait)
		if now = now.Add(wait - time.Second); s.fillCluster(context.Background(), "c1") {
			t.Fatal("没到点就试了")
		}
		now = now.Add(time.Second)
	}
	if fmt.Sprint(waits) != "[1m0s 2m0s 4m0s 8m0s 16m0s 30m0s 30m0s]" {
		t.Errorf("隔多久再试：%v", waits)
	}
	// 超时照实报：整段现查只会更久
	w.refuse = command.CodeTimeout
	now = now.Add(time.Minute)
	if _, err := s.ExecuteCommandSync(context.Background(), &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionQueryTraces, Source: command.SourceWeb, Params: traces(command.TraceListServices).ToParams()}, time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("超时：%v", err)
	}
}

// 一小时里的组多到行数上限：结果不完整，⛔ 不存、不拿来合，那一小时以后不再试；包含它的范围照旧整段现查，不含它的照常
func TestFill_TooManyGroups(t *testing.T) {
	w := newWorld(testNow.Add(-3*24*time.Hour), testNow, 4)
	crowded := testNow.Truncate(time.Hour).Add(-30 * time.Hour)
	s := newService(t, openDB(t), w, testNow)
	s.cmds = &crowdedAgent{world: w, hour: crowded}
	fillAll(t, s)
	if s.has("c1", traceParts)(crowded.Unix()) || !s.has("c1", traceParts)(crowded.Add(time.Hour).Unix()) || !s.has("c1", traceParts)(crowded.Add(-time.Hour).Unix()) {
		t.Error("只有组太多的那一小时不该存着")
	}
	day := command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: command.TimeWindow{Since: "24h"}}
	if isDirect(t, s, day) {
		t.Error("不含那一小时的范围应由各小时合")
	}
	two := day
	two.Since = "48h"
	if !isDirect(t, s, two) {
		t.Error("现查那一小时也不完整，应整段现查")
	}
}

// crowdedAgent hour 那一小时的组多到行数上限
type crowdedAgent struct {
	*world
	hour time.Time
}

func (a *crowdedAgent) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, d time.Duration) (*command.Result, error) {
	var p command.HourStatsParams
	res, err := a.world.ExecuteCommandSync(ctx, req, d)
	if err != nil || req.Action != command.ActionQueryTraces || req.Params["sub_action"] != "hour_stats" || command.ParseParams(req.Params, &p) != nil ||
		!inRanges(a.hour, p.Ranges) || len(p.Parts) == 1 && p.Parts[0] == apm.HourPartCounts {
		return res, err
	}
	var h apm.HourStats
	if err := json.Unmarshal([]byte(res.Output), &h); err != nil {
		return nil, err
	}
	h.Truncated = true
	raw, err := json.Marshal(h)
	return &command.Result{Success: true, Output: string(raw)}, err
}
