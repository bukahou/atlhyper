package errorgroups

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/testtools"
)

func openRepo(t *testing.T) database.ErrorGroupRepository {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db.ErrorGroups
}

// fakeAgent 按指令的参数回答：error_groups 交给 groups，日志交给 logs
type fakeAgent struct {
	groups func(p command.QueryTracesParams) apm.ErrorGroupsResult
	logs   []logmodel.Entry
	mu     sync.Mutex // 页面要的几份一起问
	calls  []command.QueryTracesParams
	fail   bool
	arrive func() // 每条查询到的时候；可以没有
	// oldScheme 装成旧版 Agent：结果里不带分法版本
	oldScheme bool
}

// lastGroup 最近一次只查一种错误的（几份一起问时先后不定）
func (f *fakeAgent) lastGroup() command.QueryTracesParams {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		if f.calls[i].Group {
			return f.calls[i]
		}
	}
	return command.QueryTracesParams{}
}

func (f *fakeAgent) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	if f.fail {
		return &command.Result{Success: false, Code: command.CodeFailed, Error: "boom"}, nil
	}
	var out any
	switch req.Action {
	case command.ActionQueryTraces:
		var p command.QueryTracesParams
		if err := command.ParseParams(req.Params, &p); err != nil {
			return nil, err
		}
		if f.arrive != nil {
			f.arrive()
		}
		f.mu.Lock()
		f.calls = append(f.calls, p)
		res := f.groups(p)
		f.mu.Unlock()
		if !f.oldScheme && res.Scheme == 0 {
			res.Scheme = apm.ErrorGroupScheme
		}
		out = res
	case command.ActionQueryLogs:
		if req.Params["kind"] != command.LogKindApp {
			return nil, errors.New("样例请求的日志只要应用日志")
		}
		out = logmodel.QueryResult{Logs: f.logs}
	default:
		return nil, errors.New("没想到的指令")
	}
	b, _ := json.Marshal(out)
	return &command.Result{Success: true, Output: string(b)}, nil
}

type fakeAgents struct{}

func (fakeAgents) ListAgents() ([]agentmodel.AgentInfo, error) {
	return []agentmodel.AgentInfo{{ClusterID: "c1", Status: agentmodel.StatusOnline}, {ClusterID: "off", Status: agentmodel.StatusOffline}}, nil
}

type fakeIncidents struct{ list []*aiops.Incident }

func (f fakeIncidents) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return f.list, len(f.list), nil
}

func (f fakeIncidents) ActiveImpactOwners(context.Context, string) map[string]string { return nil }

func (f fakeIncidents) GetIncidentSignals(context.Context, string) ([]aiops.MemberSignal, error) {
	return nil, nil
}

// incidentFor 主体对上这个服务的第一起；没有为空串
func incidentFor(snap *cluster.ClusterSnapshot, active []*aiops.Incident, namespace, service, env string) string {
	for _, inc := range incidentsOf(snap, active, namespace, service, env) {
		return inc.ID
	}
	return ""
}

type fakeSnaps struct{ snap *cluster.ClusterSnapshot }

func (f fakeSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return f.snap, nil }

var (
	keyTimeout = apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "TimeoutError", Operation: "POST /checkout"}
	keyOld     = apm.ErrorGroupKey{Service: "catalog", Namespace: "shop", ErrorType: "", Operation: "GET /items"}
)

func stat(k apm.ErrorGroupKey, n int64, first time.Time) apm.ErrorGroupStat {
	return apm.ErrorGroupStat{ErrorGroupKey: k, Count: n, Traces: n, FirstAt: first, LastAt: first.Add(30 * time.Second),
		Samples: []apm.ErrorSample{{TraceID: "t-" + k.Service, SpanID: "s1", Timestamp: first, Message: "context deadline exceeded",
			Stacktrace: "goroutine 1 [running]:\nexample.com/shop/inventory.(*Client).Reserve(0x1)\n\t/app/inventory/client.go:88 +0x1d\n"}}}
}

func newTestService(t *testing.T, agent *fakeAgent, now time.Time) (*Service, database.ErrorGroupRepository) {
	r := openRepo(t)
	s := NewErrorGroupService(r, agent, fakeAgents{}, fakeIncidents{list: []*aiops.Incident{{ID: "inc-7", Subject: "shop/service/checkout", SubjectNamespace: "shop", SubjectName: "checkout"}}}, nil)
	s.now = func() time.Time { return now }
	return s, r
}

// 刷新：第一次开一回并记事件；接着出现加次数；安静 24 小时后结束；再出现开新的一回
func TestRefresh_Episodes(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	var current []apm.ErrorGroupStat
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: current, ServiceRequests: map[string]int64{}}
	}}
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()
	fp := Fingerprint(keyTimeout)

	current = []apm.ErrorGroupStat{stat(keyTimeout, 3, t0.Add(-3*time.Minute))}
	s.refreshAll()
	p := agent.calls[0]
	if p.SubAction != command.TraceErrorGroups || p.StartTime != "2026-12-01T02:57:00Z" || p.EndTime != "2026-12-01T02:58:00Z" {
		t.Fatalf("刚启动只查落后 2 分钟的最近一分钟：%+v", p)
	}
	if len(agent.calls) != 1 {
		t.Fatalf("离线的集群不查：%d 次", len(agent.calls))
	}
	open, found, _ := r.OpenEpisode(ctx, "c1", fp)
	if !found || open.Count != 3 || open.IncidentID != "inc-7" {
		t.Fatalf("开了一回、记下同时的事件：%+v", open)
	}

	s.now = func() time.Time { return t0.Add(3 * time.Minute) }
	current = []apm.ErrorGroupStat{stat(keyTimeout, 2, t0.Add(-time.Minute))}
	s.refreshAll()
	if p := agent.calls[1]; p.StartTime != "2026-12-01T02:58:00Z" || p.EndTime != "2026-12-01T03:01:00Z" {
		t.Errorf("接着上次刷新到的时刻：%+v", p)
	}
	if open, _, _ := r.OpenEpisode(ctx, "c1", fp); open.Count != 5 {
		t.Errorf("同一回加次数：%d", open.Count)
	}

	// 隔了 26 小时：分段补完中间那段（每段不超过 10 分钟，一轮最多补 refreshMaxSegments 段）；先结束上一回，再开新的一回
	later := t0.Add(26 * time.Hour)
	s.now = func() time.Time { return later }
	current = []apm.ErrorGroupStat{stat(keyTimeout, 1, later.Add(-3*time.Minute))}
	agent.groups = inWindow(func() []apm.ErrorGroupStat { return current })
	for range 30 {
		s.refreshAll()
	}
	if p := agent.calls[2]; p.StartTime != "2026-12-01T03:01:00Z" || p.EndTime != "2026-12-01T03:11:00Z" {
		t.Errorf("中间断了很久：从上次刷新到的时刻起分段补：%+v", p)
	}
	if at, _, _ := r.RefreshedUntil(ctx, "c1"); !at.Equal(later.Add(-refreshLag)) {
		t.Errorf("补完后刷新到现在（落后 2 分钟）：%v", at)
	}
	eps, _ := r.ListEpisodes(ctx, "c1", fp, 10)
	if len(eps) != 2 || eps[1].EndedAt.IsZero() || !eps[0].EndedAt.IsZero() {
		t.Fatalf("两回，旧的已结束：%+v", eps)
	}
}

func TestList_States(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-time.Hour), t0
	keyRising := apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "PoolExhausted", Operation: "SELECT"}
	keyKnown := apm.ErrorGroupKey{Service: "catalog", Namespace: "shop", ErrorType: "NotFound", Operation: "GET /items/{id}"}
	agent := &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		g1 := stat(keyTimeout, 40, from.Add(10*time.Minute))
		g1.Buckets = []int64{0, 40}
		g2 := stat(keyOld, 5, from)
		g2.Buckets = []int64{3, 2}
		g3 := stat(keyRising, 30, from)
		g3.Buckets = []int64{10, 20}
		g4 := stat(keyKnown, 2, from)
		g4.Buckets = []int64{1, 1}
		return apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 1800, Groups: []apm.ErrorGroupStat{g1, g2, g3, g4},
			BaselineDays: 7, Baseline: []apm.ErrorGroupBaseline{{ErrorGroupKey: keyRising, Count: 14}, {ErrorGroupKey: keyOld, Count: 70}},
			ServiceRequests: map[string]int64{"checkout": 400, "catalog": 1000}}
	}}
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()
	old := t0.Add(-72 * time.Hour)
	for _, k := range []apm.ErrorGroupKey{keyOld, keyRising, keyKnown} {
		if err := r.UpsertGroup(ctx, &database.ErrorGroup{ClusterID: "c1", Fingerprint: Fingerprint(k), Service: k.Service, Namespace: "shop", ErrorType: k.ErrorType, Operation: k.Operation, FirstSeen: old, LastSeen: old}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.MarkKnown(ctx, "c1", Fingerprint(keyKnown), "alice"); err != nil {
		t.Fatal(err)
	}

	l, err := s.List(ctx, ListQuery{ClusterID: "c1", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, it := range l.Items {
		states[it.Service+"/"+it.Type] = it.State
		if it.SampleMessage != "" {
			t.Errorf("没有 traces.read 时样例信息置空：%q", it.SampleMessage)
		}
	}
	want := map[string]string{"checkout/TimeoutError": "new", "catalog/": "ongoing", "checkout/PoolExhausted": "rising", "catalog/NotFound": "known"}
	for k, v := range want {
		if states[k] != v {
			t.Errorf("%s：%s，期望 %s", k, states[k], v)
		}
	}
	if l.Items[0].Count != 40 || l.Summary.Kinds != 4 || l.Summary.Occurrences != 77 || l.Summary.TopService != "checkout" || l.Summary.TopServiceCount != 70 || l.Summary.TopServicePct != 90.9 {
		t.Errorf("按次数排、概况：%+v", l.Summary)
	}
	if l.Summary.ByState != (model.ErrorStateCounts{New: 1, Rising: 1, Ongoing: 1, Known: 1}) {
		t.Errorf("各状态的种数：%+v", l.Summary.ByState)
	}
	if l.Items[0].Affected.Pct != 10 || !l.ContentHidden || !l.Rules.RisingApplies {
		t.Errorf("影响 40/400：%+v", l.Items[0].Affected)
	}
	if l.PerStep.Fresh[1] != 40 || l.PerStep.Old[0] != 14 || l.PerStep.Old[1] != 23 {
		t.Errorf("新出现的单独算：%+v", l.PerStep)
	}
	if p := agent.calls[0]; p.BaselineDays != 7 || !p.Series || p.Limit != maxListGroups {
		t.Errorf("一小时：比过去 7 天同一时段：%+v", p)
	}

	only, _ := s.List(ctx, ListQuery{ClusterID: "c1", From: from, To: to, State: model.ErrorStateRising, CanReadContent: true})
	if len(only.Items) != 1 || only.Items[0].Type != "PoolExhausted" || only.Summary.Kinds != 4 || only.Items[0].SampleMessage == "" {
		t.Errorf("按状态筛，概况仍是全部：%+v", only)
	}

	// 超过一天不比同一时段，也就不判变多
	agent.calls = nil
	long, _ := s.List(ctx, ListQuery{ClusterID: "c1", From: t0.Add(-48 * time.Hour), To: t0})
	if long.Rules.RisingApplies || agent.calls[0].BaselineDays != 0 {
		t.Errorf("两天：不比同一时段：%+v %+v", long.Rules, agent.calls[0])
	}
}

func TestDetail(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-time.Hour), t0
	empty := false
	agent := &fakeAgent{
		groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
			res := apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 1800, ServiceRequests: map[string]int64{"checkout": 200}, Dimensions: []apm.ErrorDimension{{Field: "pod", Value: "checkout-1", Count: 10}}}
			if !empty {
				g := stat(keyTimeout, 20, from.Add(time.Minute))
				g.Buckets = []int64{5, 15}
				res.Groups = []apm.ErrorGroupStat{g}
			}
			return res
		},
		logs: []logmodel.Entry{{Timestamp: from, ServiceName: "gateway", Severity: "ERROR", Body: "upstream timeout", TraceId: "t-checkout"}},
	}
	s, r := newTestService(t, agent, t0)
	// 被终止的容器只取这个服务（checkout）的 Pod：同命名空间别的服务（inventory-db）的不算
	s.snaps = fakeSnaps{snap: &cluster.ClusterSnapshot{
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}}},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Name: "checkout-1", Namespace: "shop"}, Labels: map[string]string{"app": "checkout"},
				Containers: []cluster.PodContainerDetail{{Name: "app", LastTerminationTime: from.Add(5 * time.Minute).Format(time.RFC3339), LastTerminationReason: "OOMKilled"}}},
			{Summary: cluster.PodSummary{Name: "inventory-db-0", Namespace: "shop"}, Labels: map[string]string{"app": "inventory-db"},
				Containers: []cluster.PodContainerDetail{{Name: "db", LastTerminationTime: from.Add(6 * time.Minute).Format(time.RFC3339), LastTerminationReason: "Error"}}},
		}}}
	ctx := context.Background()
	fp := Fingerprint(keyTimeout)

	// 还没刷新进库：从列表里认出这一种
	d, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: fp, From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if d.Group.Count != 20 || d.Stack != nil || len(d.Samples) != 0 || len(d.Logs) != 0 || !d.Locks.Content || !d.Locks.Logs {
		t.Errorf("没有权限：不给堆栈、样例、日志：%+v", d)
	}
	if len(d.Dimensions) != 1 || d.Dimensions[0].Pct != 50 || len(d.Kills) != 1 || d.Kills[0].Pod != "checkout-1" || d.Kills[0].Reason != "OOMKilled" {
		t.Errorf("分布与这个服务被终止的容器：%+v %+v", d.Dimensions, d.Kills)
	}
	// 还没有回合：代码改动从第一次出现（from+1 分钟）看起，到现在为止
	if d.CodeWindow != (model.ErrorCodeWindowRange{From: "2026-12-01T02:01:00Z", To: "2026-12-01T03:00:00Z"}) {
		t.Errorf("代码改动看的时段（没有回合）：%+v", d.CodeWindow)
	}
	last := agent.lastGroup()
	if !last.Group || last.Service != "checkout" || last.Operation != "POST /checkout" || last.ErrorType != "TimeoutError" || last.Samples != detailSamples {
		t.Errorf("精确到这一种：%+v", last)
	}

	full, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: fp, From: from, To: to, CanReadContent: true, CanReadLogs: true})
	if err != nil {
		t.Fatal(err)
	}
	if full.Stack == nil || full.Stack.Frames[0].Line != 88 || len(full.Samples) != 1 || len(full.Logs) != 1 || full.Locks.Content {
		t.Errorf("有权限：%+v", full)
	}
	if full.Logs[0].Level != logmodel.LevelError {
		t.Errorf("日志行带级别类别（页面按它配色）：%+v", full.Logs[0])
	}

	// 这段时间一次都没有：用库里的补一个空的
	if err := r.UpsertGroup(ctx, &database.ErrorGroup{ClusterID: "c1", Fingerprint: fp, Service: keyTimeout.Service, Namespace: "shop", ErrorType: keyTimeout.ErrorType, Operation: keyTimeout.Operation, FirstSeen: t0.Add(-72 * time.Hour), LastSeen: t0.Add(-70 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	empty = true
	s.query = newAgentQuery(agent) // 不用上面的缓存
	quiet, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: fp, From: from, To: to})
	if err != nil || quiet.Group.Count != 0 || len(quiet.Group.Series) != 2 || quiet.Group.FirstSeen != "2026-11-28T03:00:00Z" {
		t.Errorf("没有出现时：%+v %v", quiet, err)
	}
	if quiet.CodeWindow != (model.ErrorCodeWindowRange{From: "2026-11-28T03:00:00Z", To: "2026-11-28T04:00:00Z"}) {
		t.Errorf("代码改动看的时段（库里的第一次出现）：%+v", quiet.CodeWindow)
	}
	// 有回合时从最近一回的开始看起
	if err := r.InsertEpisode(ctx, &database.ErrorGroupEpisode{ClusterID: "c1", Fingerprint: fp, StartedAt: t0.Add(-71 * time.Hour), EndedAt: t0.Add(-70 * time.Hour), Count: 3}); err != nil {
		t.Fatal(err)
	}
	if err := r.InsertEpisode(ctx, &database.ErrorGroupEpisode{ClusterID: "c1", Fingerprint: fp, StartedAt: t0.Add(-20 * time.Minute), Count: 1}); err != nil {
		t.Fatal(err)
	}
	withEp, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: fp, From: from, To: to})
	if err != nil || withEp.CodeWindow != (model.ErrorCodeWindowRange{From: "2026-12-01T02:40:00Z", To: "2026-12-01T03:00:00Z"}) {
		t.Errorf("代码改动看的时段（最近一回）：%+v %v", withEp.CodeWindow, err)
	}

	if _, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: "0123456789abcdef", From: from, To: to}); !errors.Is(err, model.ErrErrorGroupNotFound) {
		t.Errorf("没有这一种：%v", err)
	}
	if _, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: "../x", From: from, To: to}); !errors.Is(err, model.ErrErrorGroupNotFound) {
		t.Errorf("不合格的指纹：%v", err)
	}
	if err := s.MarkKnown(ctx, "c1", "0123456789abcdef", "alice"); !errors.Is(err, model.ErrErrorGroupNotFound) {
		t.Errorf("标不存在的：%v", err)
	}
}

func TestAgentFailure(t *testing.T) {
	s, _ := newTestService(t, &fakeAgent{fail: true}, time.Now())
	if _, err := s.List(context.Background(), ListQuery{ClusterID: "c1", From: time.Now().Add(-time.Hour), To: time.Now()}); !errors.Is(err, ErrAgentQuery) {
		t.Errorf("Agent 查询失败：%v", err)
	}
}

// 看 7 天时：最近 24 小时里第一次出现的才算新出现；第一次在前几天、天天都有的是持续；三天前又来、一直没停的也是持续。
// 图上只有新出现的（服务端的）单独一种颜色
func TestList_WeekNewMeansLastDay(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-7*24*time.Hour), t0
	daily := apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "PoolExhausted", Operation: "SELECT"}
	client := apm.ErrorGroupKey{Service: "web", Namespace: "shop", ErrorType: "400", Operation: "POST /login", Class: apm.ErrorClassClient}
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		fresh, old, bad := stat(keyTimeout, 3, t0.Add(-2*time.Hour)), stat(daily, 4737, t0.Add(-5*24*time.Hour)), stat(client, 9, t0.Add(-time.Hour))
		fresh.Buckets, old.Buckets, bad.Buckets = []int64{0, 3}, []int64{2000, 2737}, []int64{0, 9}
		return apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 302400, Groups: []apm.ErrorGroupStat{fresh, old, bad}}
	}}
	s, _ := newTestService(t, agent, t0)
	l, err := s.List(context.Background(), ListQuery{ClusterID: "c1", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, it := range l.Items {
		states[it.Type] = it.State
	}
	if states["TimeoutError"] != model.ErrorStateNew || states["PoolExhausted"] != model.ErrorStateOngoing || states["400"] != model.ErrorStateNew {
		t.Errorf("%v", states)
	}
	if l.Rules.FreshHours != 24 || l.Summary.ByState.New != 2 {
		t.Errorf("%+v %+v", l.Rules, l.Summary.ByState)
	}
	if l.PerStep.Fresh[1] != 3 || l.PerStep.Old[1] != 2737+9 {
		t.Errorf("图上只有服务端新出现的单独一种颜色：%+v", l.PerStep)
	}
}

func TestStateOf(t *testing.T) {
	from := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	before := from.Add(-48 * time.Hour)
	longAgo := from.Add(-30 * 24 * time.Hour)
	cases := []struct {
		name string
		in   stateInput
		want string
	}{
		{"第一次在窗口里", stateInput{windowFrom: from, firstSeen: from.Add(time.Minute)}, model.ErrorStateNew},
		{"又出现", stateInput{windowFrom: from, firstSeen: before, episodes: 2, latestEpisodeStart: from.Add(time.Minute)}, model.ErrorStateBack},
		{"只有一回、不是窗口里开始的", stateInput{windowFrom: from, firstSeen: before, episodes: 1, latestEpisodeStart: before}, model.ErrorStateOngoing},
		{"变多（标了已知也提醒）", stateInput{windowFrom: from, firstSeen: longAgo, count: 30, baselineCount: 70, baselineDays: 7, known: true}, model.ErrorStateRising},
		{"刚好 3 倍", stateInput{windowFrom: from, firstSeen: longAgo, count: 30, baselineCount: 70, baselineDays: 7}, model.ErrorStateRising},
		{"不到 3 倍", stateInput{windowFrom: from, firstSeen: longAgo, count: 29, baselineCount: 70, baselineDays: 7}, model.ErrorStateOngoing},
		{"过去一次都没有：不判变多", stateInput{windowFrom: from, firstSeen: before, count: 30, baselineDays: 7}, model.ErrorStateOngoing},
		{"已知", stateInput{windowFrom: from, firstSeen: before, known: true}, model.ErrorStateKnown},
		// 刚出现两天、每天次数平稳：只按存在的 2 天平均，不按 7 天（原来会被标成变多）
		{"两天前出现、次数平稳", stateInput{windowFrom: from, firstSeen: before, count: 10, baselineCount: 20, baselineDays: 7}, model.ErrorStateOngoing},
		{"两天前出现、比这两天平均多 3 倍", stateInput{windowFrom: from, firstSeen: before, count: 30, baselineCount: 20, baselineDays: 7}, model.ErrorStateRising},
		{"出现不满一天：没有可比的日子", stateInput{windowFrom: from, firstSeen: from.Add(-12 * time.Hour), count: 30, baselineCount: 1, baselineDays: 7}, model.ErrorStateOngoing},
	}
	day := from.Add(6 * 24 * time.Hour)
	cases = append(cases, []struct {
		name string
		in   stateInput
		want string
	}{
		{"看 7 天、第一次在前几天", stateInput{windowFrom: from, freshFrom: day, firstSeen: from.Add(time.Hour)}, model.ErrorStateOngoing},
		{"看 7 天、最近一天里第一次", stateInput{windowFrom: from, freshFrom: day, firstSeen: day}, model.ErrorStateNew},
		{"看 7 天、前几天又来的", stateInput{windowFrom: from, freshFrom: day, firstSeen: before, episodes: 2, latestEpisodeStart: from.Add(time.Hour)}, model.ErrorStateOngoing},
		{"看 7 天、最近一天里又来的", stateInput{windowFrom: from, freshFrom: day, firstSeen: before, episodes: 2, latestEpisodeStart: day.Add(time.Hour)}, model.ErrorStateBack},
	}...)
	for _, c := range cases {
		if c.in.freshFrom.IsZero() {
			c.in.freshFrom = c.in.windowFrom // 不超过一天的时间范围
		}
		if got := stateOf(c.in); got != c.want {
			t.Errorf("%s：%s，期望 %s", c.name, got, c.want)
		}
	}
}

// 错误页「服务」下拉：这段时间出过错的服务与次数（多的在前）；按一个服务筛时清单只剩它，下拉照样列全部
func TestList_ServiceOptions(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-time.Hour), t0
	a := apm.ErrorGroupKey{Service: "checkout", Namespace: "shop", ErrorType: "Timeout", Operation: "POST /pay"}
	b := apm.ErrorGroupKey{Service: "catalog", Namespace: "shop", ErrorType: "NotFound", Operation: "GET /items"}
	agent := &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		groups := []apm.ErrorGroupStat{stat(a, 40, from), stat(b, 7, from)}
		if p.Service != "" {
			kept := []apm.ErrorGroupStat{}
			for _, g := range groups {
				if g.Service == p.Service {
					kept = append(kept, g)
				}
			}
			groups = kept
		}
		return apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 1800, Groups: groups}
	}}
	s, _ := newTestService(t, agent, t0)
	l, err := s.List(context.Background(), ListQuery{ClusterID: "c1", From: from, To: to, Service: "catalog"})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Items) != 1 || len(l.Services) != 2 || l.Services[0].Name != "checkout" || l.Services[0].Count != 40 {
		t.Errorf("items=%d services=%+v", len(l.Items), l.Services)
	}
	// 筛过的与「服务」下拉要的不筛的那份一起查：两条都到了才放行，一条接一条的话第一条等不到第二条
	var arrived atomic.Int32
	both := make(chan struct{})
	agent.arrive = func() {
		if arrived.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-time.After(5 * time.Second):
			t.Error("两条没有一起查")
		}
	}
	if _, err := s.List(context.Background(), ListQuery{ClusterID: "c1", From: from.Add(-time.Hour), To: to, Service: "catalog"}); err != nil {
		t.Fatal(err)
	}
	if n := arrived.Load(); n != 2 {
		t.Errorf("查了 %d 条", n)
	}
}

// 重启后接着刷：新的进程从库里记的进度起查，停机期间的错误不漏
func TestRefresh_ResumesAfterRestart(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := &fakeAgent{groups: func(command.QueryTracesParams) apm.ErrorGroupsResult {
		return apm.ErrorGroupsResult{Groups: nil, ServiceRequests: map[string]int64{}}
	}}
	s, r := newTestService(t, agent, t0)
	s.refreshAll() // 刷到 02:58
	if at, found, err := r.RefreshedUntil(context.Background(), "c1"); err != nil || !found || !at.Equal(t0.Add(-2*time.Minute)) {
		t.Fatalf("进度应记进库：%v %v %v", at, found, err)
	}

	// 「重启」：新的服务实例，10 分钟后
	restarted := NewErrorGroupService(r, agent, fakeAgents{}, fakeIncidents{}, nil)
	restarted.now = func() time.Time { return t0.Add(10 * time.Minute) }
	restarted.refreshAll()
	p := agent.calls[len(agent.calls)-1]
	if p.StartTime != "2026-12-01T02:58:00Z" || p.EndTime != "2026-12-01T03:08:00Z" {
		t.Errorf("应从库里记的进度接着查：%+v", p)
	}
}

// 代码改动看哪段：从开始起一小时，不超过现在；离现在不到 1 分钟时取 1 分钟；没有开始时间时取到现在为止的一小时
func TestCodeWindowFor(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		start    time.Time
		from, to string
	}{
		{"早就开始", now.Add(-3 * time.Hour), "2026-12-01T09:00:00Z", "2026-12-01T10:00:00Z"},
		{"不到一小时前", now.Add(-10 * time.Minute), "2026-12-01T11:50:00Z", "2026-12-01T12:00:00Z"},
		{"刚开始", now.Add(-20 * time.Second), "2026-12-01T11:59:40Z", "2026-12-01T12:00:40Z"},
		{"没有开始时间", time.Time{}, "2026-12-01T11:00:00Z", "2026-12-01T12:00:00Z"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := codeWindowFor(c.start, now); got != (model.ErrorCodeWindowRange{From: c.from, To: c.to}) {
				t.Errorf("%+v，应为 %s ~ %s", got, c.from, c.to)
			}
		})
	}
}

// inWindow 只回答出现时刻落在这次查询的那一段里的错误
func inWindow(all func() []apm.ErrorGroupStat) func(p command.QueryTracesParams) apm.ErrorGroupsResult {
	return func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		start, _ := time.Parse(time.RFC3339, p.StartTime)
		end, _ := time.Parse(time.RFC3339, p.EndTime)
		out := []apm.ErrorGroupStat{}
		for _, g := range all() {
			if !g.FirstAt.Before(start) && g.FirstAt.Before(end) {
				out = append(out, g)
			}
		}
		return apm.ErrorGroupsResult{Groups: out, ServiceRequests: map[string]int64{}}
	}
}

// Master 停了 40 分钟：重启后从库里记的进度起分段补（每段不超过 10 分钟），停机中间出现的错误照样进回合与次数
func TestRefresh_CatchesUpLongOutage(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := &fakeAgent{}
	errs := []apm.ErrorGroupStat{}
	agent.groups = inWindow(func() []apm.ErrorGroupStat { return errs })
	s, r := newTestService(t, agent, t0)
	s.refreshAll() // 刷到 02:58

	errs = []apm.ErrorGroupStat{stat(keyTimeout, 4, t0.Add(5*time.Minute))} // 03:05，停机期间
	restarted := NewErrorGroupService(r, agent, fakeAgents{}, fakeIncidents{}, nil)
	restarted.now = func() time.Time { return t0.Add(40 * time.Minute) }
	restarted.refreshAll()
	var got []string
	for _, p := range agent.calls[1:] {
		got = append(got, p.StartTime[11:16]+"-"+p.EndTime[11:16])
	}
	if want := "02:58-03:08 03:08-03:18 03:18-03:28 03:28-03:38"; strings.Join(got, " ") != want {
		t.Errorf("分段补：%v，要 %s", got, want)
	}
	open, found, _ := r.OpenEpisode(context.Background(), "c1", Fingerprint(keyTimeout))
	if !found || open.Count != 4 {
		t.Errorf("停机中间的错误进了回合：%+v %v", open, found)
	}
	if at, _, _ := r.RefreshedUntil(context.Background(), "c1"); !at.Equal(t0.Add(38 * time.Minute)) {
		t.Errorf("刷新到 03:38：%v", at)
	}
}

// 错误回合挂事件：事件主体是工作负载、或是名字不同的 K8s Service 时，按服务名对应规则认出是不是这个服务
func TestIncidentFor_ByServiceRule(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway"}}},
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}}},
		OTel:        &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway"}}},
	}
	byWorkload := []*aiops.Incident{{ID: "inc-1", Subject: "shop/deployment/gateway", SubjectNamespace: "shop", SubjectName: "gateway"}}
	if got := incidentFor(snap, byWorkload, "shop", "gateway-dev", ""); got != "inc-1" {
		t.Errorf("主体是这个服务的 Deployment：%q", got)
	}
	byK8sName := []*aiops.Incident{{ID: "inc-2", Subject: "shop/service/gateway", SubjectNamespace: "shop", SubjectName: "gateway"}}
	if got := incidentFor(snap, byK8sName, "shop", "gateway-dev", ""); got != "inc-2" {
		t.Errorf("主体是同一个服务的 K8s Service：%q", got)
	}
	if got := incidentFor(snap, byWorkload, "shop", "user-dev", ""); got != "" {
		t.Errorf("别的服务不挂：%q", got)
	}
	if got := incidentFor(nil, byK8sName, "shop", "gateway", ""); got != "inc-2" {
		t.Errorf("没有快照时照旧按同名：%q", got)
	}
}

// 测试工具名单：名单命名空间里的错误不列、不算进种数 / 次数 / 按服务计数 / 每格次数；名单为空时照算（阳性对照）
func TestList_HidesTestToolNamespaces(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	from, to := t0.Add(-time.Hour), t0
	keyTool := apm.ErrorGroupKey{Service: "tool-a", Namespace: "shop", ErrorType: "Injected", Operation: "GET /fault"}
	agent := &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		g1 := stat(keyTimeout, 40, from)
		g1.Buckets = []int64{10, 30}
		g2 := stat(keyTool, 7, from)
		g2.Namespace = "example-testing"
		g2.Buckets = []int64{3, 4}
		return apm.ErrorGroupsResult{From: from, To: to, StepSeconds: 1800, Groups: []apm.ErrorGroupStat{g1, g2},
			ServiceRequests: map[string]int64{keyTimeout.Service: 400, "tool-a": 100}}
	}}
	s, _ := newTestService(t, agent, t0)
	ctx := context.Background()
	hidden := testtools.List{Namespaces: testtools.Namespaces{"example-testing"}}
	l, err := s.List(ctx, ListQuery{ClusterID: "c1", From: from, To: to, Hidden: hidden})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Items) != 1 || l.Items[0].Service != keyTimeout.Service {
		t.Fatalf("名单里的错误不应列出：%+v", l.Items)
	}
	if l.Summary.Kinds != 1 || l.Summary.Occurrences != 40 || l.Summary.TopService != keyTimeout.Service || l.Summary.TopServicePct != 100 {
		t.Errorf("汇总不应算名单里的：%+v", l.Summary)
	}
	if got := l.PerStep.Fresh[0] + l.PerStep.Old[0] + l.PerStep.Fresh[1] + l.PerStep.Old[1]; got != 40 {
		t.Errorf("每格次数不应算名单里的：%d", got)
	}
	for _, svc := range l.Services {
		if svc.Name == "tool-a" {
			t.Errorf("服务下拉不应有名单里的服务：%+v", l.Services)
		}
	}
	all, err := s.List(ctx, ListQuery{ClusterID: "c1", From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if all.Summary.Kinds != 2 || all.Summary.Occurrences != 47 {
		t.Errorf("阳性对照：名单为空时照算：%+v", all.Summary)
	}
}
