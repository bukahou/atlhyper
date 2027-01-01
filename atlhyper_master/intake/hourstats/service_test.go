package hourstats

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

var testNow = time.Date(2026, 12, 20, 9, 25, 3, 0, time.UTC)

func openDB(t *testing.T) *database.DB {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db
}

// newService 主控启动时的样子：读回存着的，后台循环由测试自己一条条推
func newService(t testing.TB, db *database.DB, w *world, now time.Time) *Service {
	t.Helper()
	s := NewHourStatsService(db.HourStats, db.DayStats, w, w)
	s.now = func() time.Time { return now }
	if err := s.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.readings == nil {
		s.unsupported[asker{"c1", groupHistory}] = now.Add(10 * 365 * 24 * time.Hour)
	}
	return s
}

// fillAll 后台一直做到没有要备的
func fillAll(t testing.TB, s *Service) (steps int) {
	t.Helper()
	for s.fillCluster(context.Background(), "c1") {
		if steps++; steps > 500 {
			t.Fatal("一直备不完")
		}
	}
	return steps
}

func ask[T any](t *testing.T, r agentquery.CommandRunner, p command.QueryParams) T {
	t.Helper()
	action := command.ActionQueryTraces
	if _, ok := p.(command.QueryLogsParams); ok {
		action = command.ActionQueryLogs
	}
	res, err := r.ExecuteCommandSync(context.Background(), &model.CreateCommandRequest{ClusterID: "c1", Action: action, Source: command.SourceWeb, Params: p.ToParams()}, time.Second)
	if err != nil || !res.Success {
		t.Fatalf("%v %+v", err, res)
	}
	var out T
	if err := json.Unmarshal([]byte(res.Output), &out); err != nil {
		t.Fatalf("不是由各小时合出来的：%.80s", res.Output)
	}
	return out
}

func traces(sub string) command.QueryTracesParams {
	return command.QueryTracesParams{SubAction: sub, TimeWindow: command.TimeWindow{Since: "10080m"}}
}

// 7 天：由各小时合出来的与把每个请求逐个算的一致。次数、出错、平均、每秒次数完全相同，分位数差不超过一格；
// 同一个服务的同一个数在列表、依赖图上逐字相同，曲线各点的出错数加起来等于总数
func TestAnswers_SameAsCountingEveryRequest(t *testing.T) {
	from, to := testNow.Truncate(anchorStep).Add(-7*24*time.Hour), testNow.Truncate(anchorStep)
	w := newWorld(from.Add(-24*time.Hour), to, 24)
	s := newService(t, openDB(t), w, testNow)
	fillAll(t, s)
	w.take()

	window := []command.HourRange{{From: from, To: to}}
	want := groupSpans(w.spans, window, func(f fakeSpan) (apm.ServiceRef, bool) { return f.ref(), !f.client })
	services := ask[[]apm.APMService](t, s, traces(command.TraceListServices))
	topo := ask[apm.Topology](t, s, traces(command.TraceTopology))
	series := ask[apm.ServicesTimeSeries](t, s, traces(command.TraceServicesSeries))
	if len(services) != len(want) || len(series.Services) != len(want) || series.StepSeconds != 21600 {
		t.Fatalf("服务 %d 个、曲线 %d 条（格宽 %d），应有 %d 个", len(services), len(series.Services), series.StepSeconds, len(want))
	}
	for i, got := range services {
		spans := want[got.Ref()]
		st := statsOf(spans)
		name := fmtRef(got.Ref())
		if got.SpanCount != st.Count || got.ErrorCount != st.Errors || got.AvgDurationMs != apm.RoundTo(float64(st.SumNs)/float64(st.Count)/1e6, 2) ||
			got.RPS != apm.RoundRPS(float64(st.Count)/(7*86400)) || got.SuccessRate != apm.RoundTo(1-float64(st.Errors)/float64(st.Count), 4) {
			t.Errorf("%s：%+v，逐个算是 %+v", name, got, st)
		}
		checkQuantile(t, name+" P50", got.P50Ms, spans, 0.5)
		checkQuantile(t, name+" P95", got.P95Ms, spans, 0.95)
		checkQuantile(t, name+" P99", got.P99Ms, spans, 0.99)
		var latest, slow int64
		for _, f := range spans {
			latest = max(latest, f.at.UnixNano())
			if f.durNs > apm.HighP99LatencyMs*1e6 {
				slow = max(slow, f.at.UnixNano())
			}
		}
		if got.LatestSpanUnixNano != latest || got.LatestSlowUnixNano != slow || got.WorkloadName != got.Name || got.WorkloadKind != "Deployment" {
			t.Errorf("%s 最新的请求与工作负载：%+v", name, got)
		}
		n := slices.IndexFunc(topo.Nodes, func(n apm.TopologyNode) bool {
			return n.Id == apm.ServiceNodeID(got.Namespace, got.Name, got.Environment)
		})
		if n < 0 || topo.Nodes[n].P95Ms != got.P95Ms || topo.Nodes[n].P99Ms != got.P99Ms || topo.Nodes[n].RPS != got.RPS || topo.Nodes[n].SuccessRate != got.SuccessRate {
			t.Errorf("%s 在依赖图上与列表不同：%+v", name, topo.Nodes)
		}
		env := got.Environment
		one := traces(command.TraceServiceSeries)
		one.Service, one.Namespace, one.Env = got.Name, got.Namespace, &env
		detail := ask[apm.ServiceTimeSeries](t, s, one)
		var errs int64
		for _, p := range detail.Points {
			errs += p.ErrorCount
		}
		if errs != st.Errors || detail.StepSeconds != 3600 || len(detail.Points) < 168 || len(series.Services[i].Points) < 28 {
			t.Errorf("%s 的曲线：%d 点、出错合计 %d，应为 %d", name, len(detail.Points), errs, st.Errors)
		}
	}

	ops := ask[[]apm.OperationStats](t, s, traces(command.TraceListOperations))
	type opKey struct {
		apm.ServiceRef
		op string
	}
	wantOps := groupSpans(w.spans, window, func(f fakeSpan) (opKey, bool) { return opKey{f.ref(), f.op}, !f.client })
	if len(ops) != len(wantOps) || !slices.IsSortedFunc(ops, func(a, b apm.OperationStats) int { return int(b.SpanCount - a.SpanCount) }) {
		t.Errorf("接口 %d 个，应有 %d 个，按请求数从多到少", len(ops), len(wantOps))
	}
	for _, o := range ops {
		spans := wantOps[opKey{apm.ServiceRef{Namespace: o.Namespace, Name: o.ServiceName, Environment: o.Environment}, o.OperationName}]
		if o.SpanCount != int64(len(spans)) {
			t.Errorf("%s %s：%d 次，应为 %d", o.ServiceName, o.OperationName, o.SpanCount, len(spans))
		}
		checkQuantile(t, o.OperationName+" P95", o.P95Ms, spans, 0.95)
	}

	// 点开一个接口看的分布：各小时加起来就是接口统计里那一行，只要这个环境的
	dev := "dev"
	one := traces(command.TraceOperationLatency)
	one.Service, one.Namespace, one.Env, one.Operation = "checkout", "shop", &dev, "POST /pay"
	var pay totals
	for _, part := range ask[[]apm.RequestStats](t, s, one) {
		if err := pay.add(part); err != nil {
			t.Fatal(err)
		}
	}
	wantPay := wantOps[opKey{apm.ServiceRef{Namespace: "shop", Name: "checkout", Environment: "dev"}, "POST /pay"}]
	if pay.count != int64(len(wantPay)) || pay.latency.Total() != uint64(len(wantPay)) {
		t.Errorf("一个接口的分布里 %d 次，应为 %d", pay.count, len(wantPay))
	}
	checkQuantile(t, "一个接口的 P95", pay.pctMs(0.95), wantPay, 0.95)

	calls := groupSpans(w.spans, window, func(f fakeSpan) (apm.ServiceRef, bool) { return f.ref(), f.source != nil })
	edges := 0
	for _, e := range topo.Edges {
		if e.Source != "shop/gateway" || e.Target == "postgresql:" {
			continue
		}
		edges++
		for ref, spans := range calls {
			if e.Target == apm.ServiceNodeID(ref.Namespace, ref.Name, ref.Environment) && e.CallCount != int64(len(spans)) {
				t.Errorf("%s → %s：%d 次，应为 %d", e.Source, e.Target, e.CallCount, len(spans))
			}
		}
	}
	peers := groupSpans(w.spans, window, func(f fakeSpan) (apm.ServiceRef, bool) { return f.ref(), f.peer != "" })
	if edges != len(calls) || !topo.CallerSide || !topo.CallerK8s || len(topo.CallerEdges) != len(peers) {
		t.Errorf("服务之间的边 %d 条（应为 %d），调用一侧 %d 组", edges, len(calls), len(topo.CallerEdges))
	}
	for _, r := range w.take() {
		if r.Params["sub_action"] != "hour_stats" {
			t.Errorf("整段现查了：%v", r.Params)
		}
	}
}

// 第一次打开（主控刚重启）：服务列表与详情各要几样。整段现查时每样都把 7 天扫一遍；
// 由各小时合出来的只现查头尾不满两小时的
func TestFirstOpen_BeforeAndAfter(t *testing.T) {
	w := newWorld(testNow.Add(-7*24*time.Hour), testNow, 8)
	db := openDB(t)
	fillAll(t, newService(t, db, w, testNow))
	w.perHour = 4 * time.Millisecond

	open := func(cmds agentquery.CommandRunner) time.Duration {
		q := agentquery.NewAgentQueryRunner(cmds)
		win := command.TimeWindow{Since: "10080m"}
		start := time.Now()
		var wg sync.WaitGroup
		wg.Go(func() {
			_, _ = apmwindow.Fetch(context.Background(), q, "c1", win, time.Minute, apmwindow.Parts{Topology: true, Operations: true})
		})
		wg.Go(func() {
			_, _, _ = apmwindow.Series(context.Background(), q, "c1", win, time.Minute, "checkout", "shop", nil)
		})
		wg.Wait()
		return time.Since(start)
	}
	w.take()
	before := open(w)
	asked := len(w.take())
	after := open(newService(t, db, w, testNow)) // 重启：只有库里的
	live := w.take()
	t.Logf("服务详情第一次打开：整段现查 %v（%d 条，各扫 168 小时），由各小时合 %v（%d 条：%s）", before.Round(time.Millisecond), asked, after.Round(time.Millisecond), len(live), names(live))
	// 用时只打出来看：机器慢、开着竞态检测时每一步都慢。快不快看下面扫了几个小时
	var hours float64
	for _, r := range live {
		var p command.HourStatsParams
		if err := command.ParseParams(r.Params, &p); err != nil || len(p.Ranges) == 0 {
			t.Fatalf("不是按小时的查询：%v", r.Params)
		}
		for _, g := range p.Ranges {
			hours += g.To.Sub(g.From).Hours()
		}
	}
	if len(live) != 3 || hours > 3*2.2 { // 服务、接口、调用各一条；服务那一份三处共用
		t.Errorf("现查了 %d 条、合计 %.1f 小时", len(live), hours)
	}
}

// 日志：柱图、各级别、按服务与环境的条数都与逐条数的相同；筛选条件照样生效；按正文搜的照旧现查
func TestAnswers_Logs(t *testing.T) {
	w := newWorld(testNow.Add(-7*24*time.Hour), testNow, 12)
	s := newService(t, openDB(t), w, testNow)
	fillAll(t, s)
	p := command.QueryLogsParams{SubAction: command.LogsHistogram, TimeWindow: command.TimeWindow{Since: "10080m"}}
	to := testNow.Truncate(anchorStep)
	count := func(keep func(fakeLog) bool) (n int64) {
		for _, l := range w.logs {
			if !l.at.Before(to.Add(-7*24*time.Hour)) && l.at.Before(to) && keep(l) {
				n++
			}
		}
		return n
	}
	all := ask[logmodel.HistogramResult](t, s, p)
	if want := count(func(fakeLog) bool { return true }); all.Total != want || all.IntervalMs != 21600_000 || len(all.Points) < 28 {
		t.Errorf("总数 %d，应为 %d；格宽 %d，%d 点", all.Total, want, all.IntervalMs, len(all.Points))
	}
	if want := count(func(l fakeLog) bool { return l.severity == "ERROR" }); all.Levels.Error != want {
		t.Errorf("错误 %d，应为 %d", all.Levels.Error, want)
	}
	if len(all.Services) != 4 || len(all.Namespaces) != 2 || len(all.Environments) != 3 {
		t.Errorf("分布：%+v %+v %+v", all.Services, all.Namespaces, all.Environments)
	}
	dev := "dev"
	p.Env, p.Level, p.Service, p.HiddenNamespaces = &dev, "error", "checkout", []string{"jobs"}
	some := ask[logmodel.HistogramResult](t, s, p)
	if want := count(func(l fakeLog) bool { return l.env == "dev" && l.severity == "ERROR" }); some.Total != want || want == 0 {
		t.Errorf("筛过的总数 %d，应为 %d", some.Total, want)
	}
	p.Level = "other"
	if got, want := ask[logmodel.HistogramResult](t, s, p).Total, count(func(l fakeLog) bool { return l.env == "dev" && l.severity == "" }); got != want {
		t.Errorf("没写级别的 %d，应为 %d", got, want)
	}
	w.take()
	p.Query = "timeout"
	res, err := s.ExecuteCommandSync(context.Background(), &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionQueryLogs, Source: command.SourceWeb, Params: p.ToParams()}, time.Second)
	if err != nil || res.Output != `"`+directAnswer+`"` {
		t.Errorf("按正文搜：%v %+v", err, res)
	}
}

// 只要应用日志：由存下的小时合出来时也不含容器日志（没有服务名的），另给同样筛选下没算进来的有几条；不限定时两类都数、不给这个数
func TestAnswers_LogsAppOnly(t *testing.T) {
	w := newWorld(testNow.Add(-7*24*time.Hour), testNow, 12)
	for i := range w.logs {
		if i%5 == 0 {
			w.logs[i].service, w.logs[i].ns, w.logs[i].env = "", "database", ""
		}
	}
	s := newService(t, openDB(t), w, testNow)
	fillAll(t, s)
	to := testNow.Truncate(anchorStep)
	count := func(keep func(fakeLog) bool) (n int64) {
		for _, l := range w.logs {
			if !l.at.Before(to.Add(-7*24*time.Hour)) && l.at.Before(to) && keep(l) {
				n++
			}
		}
		return n
	}
	p := command.QueryLogsParams{SubAction: command.LogsHistogram, TimeWindow: command.TimeWindow{Since: "10080m"}, Level: "error"}
	isError := func(l fakeLog) bool { return l.severity == "ERROR" }
	if both := ask[logmodel.HistogramResult](t, s, p); both.Total != count(isError) || both.ContainerLogs != nil {
		t.Errorf("两类都数：%d %v", both.Total, both.ContainerLogs)
	}
	p.Kind = command.LogKindApp
	got := ask[logmodel.HistogramResult](t, s, p)
	p.Kind = command.LogKindContainer
	if only := ask[logmodel.HistogramResult](t, s, p); only.Total == 0 || only.Total != count(func(l fakeLog) bool { return isError(l) && l.service == "" }) {
		t.Errorf("只数容器输出：%d", only.Total)
	}
	p.Kind = command.LogKindApp
	if want := count(func(l fakeLog) bool { return isError(l) && l.service != "" }); got.Total != want || want == 0 {
		t.Errorf("只数应用日志：%d，应为 %d", got.Total, want)
	}
	if want := count(func(l fakeLog) bool { return isError(l) && l.service == "" }); got.ContainerLogs == nil || *got.ContainerLogs != want || want == 0 {
		t.Errorf("没算进来的容器日志：%v，应为 %d", got.ContainerLogs, want)
	}
	for _, x := range got.Services {
		if x.Service == "" {
			t.Errorf("分布里也不该有它们：%+v", got.Services)
		}
	}
	p.Service = "checkout" // 按服务筛的里面本来就没有
	if got := ask[logmodel.HistogramResult](t, s, p); got.ContainerLogs == nil || *got.ContainerLogs != 0 {
		t.Errorf("按服务筛：%v", got.ContainerLogs)
	}
}
