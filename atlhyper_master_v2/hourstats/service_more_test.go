package hourstats

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 哪些查询由各小时合：够长的才合；格宽不是整小时的、别的子动作照旧现查
func TestQuestionOf(t *testing.T) {
	window := func(since string) command.TimeWindow { return command.TimeWindow{Since: since} }
	for name, c := range map[string]struct {
		p    command.QueryTracesParams
		want bool
	}{
		"7 天的服务列表":       {command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: window("10080m")}, true},
		"30 天的拓扑":        {command.QueryTracesParams{SubAction: command.TraceTopology, TimeWindow: window("720h")}, true},
		"24 小时的服务列表":     {command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: window("24h")}, true},
		"6 小时的服务列表":      {command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: window("6h")}, false},
		"24 小时一个服务的曲线":   {command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: "checkout", TimeWindow: window("24h")}, false}, // 每点 15 分钟
		"7 天一个服务的曲线":     {command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: "checkout", TimeWindow: window("168h")}, true},
		"7 天一个服务、5 分钟一格": {command.QueryTracesParams{SubAction: command.TraceServiceSeries, Service: "checkout", StepSeconds: 300, TimeWindow: window("168h")}, false},
		"链路列表":           {command.QueryTracesParams{TimeWindow: window("168h")}, false},
		"给了起止的服务列表":      {command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: command.TimeWindow{StartTime: "2026-12-10T00:00:00Z", EndTime: "2026-12-11T00:00:00+09:00"}}, true},
		"给了起止、只有 2 小时":   {command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: command.TimeWindow{StartTime: "2026-12-10T00:00:00Z", EndTime: "2026-12-10T02:00:00Z"}}, false},
		"没有给时间":          {command.QueryTracesParams{SubAction: command.TraceListServices}, false},
	} {
		got := questionOf(&model.CreateCommandRequest{Action: command.ActionQueryTraces, Params: c.p.ToParams()}, testNow)
		if (got != nil) != c.want {
			t.Errorf("%s：由各小时合 = %v", name, got != nil)
		}
	}
}

// 差哪几段：头尾不满一小时的、中间没存的；相连的并成一段
func TestUncovered(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 20, h, m, 0, 0, time.UTC) }
	have := func(hours ...int) func(int64) bool {
		return func(hour int64) bool {
			for _, h := range hours {
				if at(h, 0).Unix() == hour {
					return true
				}
			}
			return false
		}
	}
	for name, c := range map[string]struct {
		w    span
		have func(int64) bool
		want []command.HourRange
		ok   bool
	}{
		"头尾":       {span{at(1, 20), at(5, 10)}, have(0, 2, 3, 4, 5), []command.HourRange{{From: at(1, 20), To: at(2, 0)}, {From: at(5, 0), To: at(5, 10)}}, true},
		"正好整点":     {span{at(1, 0), at(4, 0)}, have(1, 2, 3), nil, true},
		"中间缺两个":    {span{at(1, 0), at(6, 0)}, have(1, 4, 5), []command.HourRange{{From: at(2, 0), To: at(4, 0)}}, true},
		"最近的还没定下来": {span{at(1, 0), at(5, 30)}, have(1, 2, 3), []command.HourRange{{From: at(4, 0), To: at(5, 30)}}, true},
		"一个都没有":    {span{at(1, 0), at(6, 0)}, have(), []command.HourRange{{From: at(1, 0), To: at(6, 0)}}, false},
	} {
		got, ok := c.w.uncovered(c.have)
		if ok != c.ok || len(got) != len(c.want) {
			t.Errorf("%s：%v %v", name, got, ok)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s：%v，应为 %v", name, got, c.want)
			}
		}
		if ok && coveredHours(c.w, got) < 1 {
			t.Errorf("%s：用上的整点 %d 个", name, coveredHours(c.w, got))
		}
	}
}

// AI 的按时间窗查服务统计：只发一条指令、带着原来的下发者与编号（指令历史照样一条对一条），数与页面相同
func TestAIQueryKeepsItsTrail(t *testing.T) {
	w := newWorld(testNow.Add(-7*24*time.Hour), testNow, 6)
	s := newService(t, openDB(t), w, testNow)
	fillAll(t, s)
	w.take()
	req := &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionQueryTraces, Source: command.SourceAI, CommandID: "cmd-1", Issuer: "chat:conv:1:user:2", UserID: 2,
		Params: traces(command.TraceTopology).ToParams()}
	res, err := s.ExecuteCommandSync(context.Background(), req, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	asked := w.take()
	if len(asked) != 1 || asked[0].CommandID != "cmd-1" || asked[0].Issuer != req.Issuer || asked[0].Source != command.SourceAI || asked[0].Params["sub_action"] != "hour_stats" {
		t.Fatalf("发出的指令：%+v", asked)
	}
	if req.Params["sub_action"] != command.TraceTopology {
		t.Error("改了调用方的参数")
	}
	var got apm.Topology
	if err := json.Unmarshal([]byte(res.Output), &got); err != nil {
		t.Fatal(err)
	}
	page := ask[apm.Topology](t, s, traces(command.TraceTopology))
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(page)
	if string(a) != string(b) {
		t.Errorf("与页面的数不同：\n%s\n%s", a, b)
	}
}

// 错误列表：各服务的请求数由各小时给，Agent 不再为它把整段数一遍；数与逐个数的相同
func TestErrorGroups_RequestsFromHours(t *testing.T) {
	w := newWorld(testNow.Add(-7*24*time.Hour), testNow, 6)
	s := newService(t, openDB(t), w, testNow)
	fillAll(t, s)
	w.take()
	groups := apm.ErrorGroupsResult{Groups: []apm.ErrorGroupStat{{Count: 3}}, ServiceRequests: map[string]int64{}}
	agent := &errorsAgent{world: w, result: groups}
	s.cmds = agent
	from, to := testNow.Add(-7*24*time.Hour+time.Hour), testNow
	p := command.QueryTracesParams{SubAction: command.TraceErrorGroups, Series: true, TimeWindow: command.TimeWindow{StartTime: from.Format(time.RFC3339), EndTime: to.Format(time.RFC3339)}}
	got := ask[apm.ErrorGroupsResult](t, s, p)
	if !agent.skipped {
		t.Error("没有让 Agent 省掉请求数那一条")
	}
	begin := from.Truncate(3 * time.Hour)
	want := groupSpans(w.spans, []command.HourRange{{From: begin, To: to}}, func(f fakeSpan) (apm.ServiceRef, bool) { return f.ref(), !f.client })
	if len(got.ServiceEnvRequests) != len(want) || len(got.Groups) != 1 {
		t.Fatalf("各服务的请求数：%+v", got.ServiceEnvRequests)
	}
	for _, r := range got.ServiceEnvRequests {
		if n := len(want[apm.ServiceRef{Namespace: r.Namespace, Name: r.Service, Environment: r.Environment}]); r.Count != int64(n) {
			t.Errorf("%+v，应为 %d", r, n)
		}
	}
	if got.ServiceRequests["gateway"] != int64(len(want[apm.ServiceRef{Namespace: "shop", Name: "gateway"}])) {
		t.Errorf("按服务名的合计：%v", got.ServiceRequests)
	}
	// 旧版 Agent 不认 no_requests，自己带了：用它的
	agent.result.ServiceEnvRequests = []apm.ServiceRequestCount{{Service: "checkout", Count: 7}}
	if got := ask[apm.ErrorGroupsResult](t, s, p); len(got.ServiceEnvRequests) != 1 || got.ServiceEnvRequests[0].Count != 7 {
		t.Errorf("旧版 Agent 自己带的：%+v", got.ServiceEnvRequests)
	}
}

type errorsAgent struct {
	*world
	result  apm.ErrorGroupsResult
	skipped bool
}

func (a *errorsAgent) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, d time.Duration) (*command.Result, error) {
	if req.Params["sub_action"] != command.TraceErrorGroups {
		return a.world.ExecuteCommandSync(ctx, req, d)
	}
	a.skipped = req.Params["no_requests"] == true
	raw, err := json.Marshal(a.result)
	return &command.Result{Success: true, Output: string(raw)}, err
}

// 存着的坏了、取法的版本旧了：不拿来合。目录里有、库里没有的也不少算
func TestStoredHoursUnusable(t *testing.T) {
	w := newWorld(testNow.Add(-2*24*time.Hour), testNow, 4)
	db := openDB(t)
	s := newService(t, db, w, testNow)
	fillAll(t, s)
	hour := testNow.Truncate(time.Hour).Add(-10 * time.Hour)
	p := command.QueryTracesParams{SubAction: command.TraceListServices, TimeWindow: command.TimeWindow{Since: "24h"}}
	if isDirect(t, s, p) {
		t.Fatal("备齐之后应由各小时合")
	}
	row := database.HourStatsRow{Payload: []byte("坏的"), ComputedAt: testNow, HourStatsKey: database.HourStatsKey{ClusterID: "c1", Part: apm.HourPartServices, Hour: hour, Scheme: apm.HourStatsScheme}}
	if err := db.HourStats.Save(context.Background(), []database.HourStatsRow{row}); err != nil {
		t.Fatal(err)
	}
	if !isDirect(t, s, p) {
		t.Error("存着的一小时坏了，应整段现查")
	}
	row.Scheme--
	if err := db.HourStats.Save(context.Background(), []database.HourStatsRow{row}); err != nil {
		t.Fatal(err)
	}
	if newService(t, db, w, testNow).has("c1", []string{apm.HourPartServices})(hour.Unix()) {
		t.Error("旧取法存下的小时不该算存着")
	}
	db = openDB(t)
	s = newService(t, db, w, testNow)
	fillAll(t, s)
	if _, err := db.HourStats.DeleteBefore(context.Background(), traceParts, hour); err != nil {
		t.Fatal(err)
	}
	if !isDirect(t, s, p) {
		t.Error("目录里有、库里没有时应整段现查")
	}
	if n, err := s.purgeHours(traceParts)(context.Background(), testNow); err != nil || n == 0 {
		t.Errorf("清理：%d %v", n, err)
	}
	if s.has("c1", []string{apm.HourPartServices})(testNow.Truncate(time.Hour).Add(-2 * time.Hour).Unix()) {
		t.Error("清理之后目录里还有")
	}
}
