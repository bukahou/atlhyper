package probes

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

var now = time.Date(2026, 12, 1, 12, 10, 0, 0, time.UTC)

func attempts(codes ...int) []probe.Attempt {
	out := []probe.Attempt{}
	for _, c := range codes {
		a := probe.Attempt{At: now.Format(time.RFC3339), Path: "/", StatusCode: c}
		if c == 0 {
			a.ErrorType = probe.ErrorConnect
		}
		out = append(out, a)
	}
	return out
}

// opened 以前打开成功过（或有人填过检查地址）的域名：4xx 也算没打开
func opened(t probe.Target) rule { return rule{target: t, verifiedFrom: fromStart} }

func TestBuildItem(t *testing.T) {
	def := probe.DefaultTarget("shop.example.com")
	cases := []struct {
		name  string
		t     probe.Target
		l     *probe.HostLatest
		state string
		tag   string
		fails int
	}{
		{"没有结果", def, nil, model.ProbeStateUnknown, model.ProbeTagNoData, 0},
		{"打得开", def, &probe.HostLatest{Attempts: attempts(200, 0, 0)}, model.ProbeStateOK, model.ProbeTagReachable, 0},
		{"刚失败两次", def, &probe.HostLatest{Attempts: attempts(0, 503, 200)}, model.ProbeStateFailing, model.ProbeTagFailing, 2},
		{"连续三次", def, &probe.HostLatest{Attempts: attempts(0, 503, 0, 200)}, model.ProbeStateDown, model.ProbeTagUnreachable, 3},
		{"默认 3xx 也算打得开", def, &probe.HostLatest{Attempts: attempts(307, 302)}, model.ProbeStateOK, model.ProbeTagRedirected, 0},
		{"以前打开过的，4xx 不算打得开", def, &probe.HostLatest{Attempts: attempts(404, 404, 404)}, model.ProbeStateDown, model.ProbeTagUnreachable, 3},
		{"只认 2xx 时 3xx 算失败", probe.Target{Host: "a.example.com", Path: "/", Expect: probe.Expect2xx, IntervalSeconds: 30, FailAfter: 3},
			&probe.HostLatest{Attempts: attempts(302, 302, 302)}, model.ProbeStateDown, model.ProbeTagUnreachable, 3},
	}
	for _, c := range cases {
		it := buildItem(opened(c.t), c.l, nil, now)
		if it.State != c.state || it.Tag != c.tag || it.ConsecutiveFailures != c.fails || len(it.Bars) != model.ProbeBarCount {
			t.Errorf("%s：%s %s %d %d 格", c.name, it.State, it.Tag, it.ConsecutiveFailures, len(it.Bars))
		}
	}
}

// 恢复计时用的最近一次失败：最近几次里新 → 旧第一个没打开的；都打得开时为零（期望不同，算不算失败不同）
func TestStatusOf_LastFailureAt(t *testing.T) {
	def := probe.DefaultTarget("shop.example.com")
	l := &probe.HostLatest{Attempts: attempts(200, 503, 200, 0)}
	l.Attempts[1].At = now.Add(-30 * time.Second).Format(time.RFC3339)
	l.Attempts[3].At = now.Add(-90 * time.Second).Format(time.RFC3339)
	if st := statusOf(opened(def), l, now); !st.LastFailureAt.Equal(now.Add(-30*time.Second)) || st.ConsecutiveFailures != 0 || st.Down {
		t.Errorf("最近一次打得开、之前失败过：%+v", st)
	}
	if st := statusOf(opened(def), &probe.HostLatest{Attempts: attempts(200, 302)}, now); !st.LastFailureAt.IsZero() {
		t.Errorf("都打得开：%v", st.LastFailureAt)
	}
	only2xx := probe.Target{Host: "a.example.com", Path: "/", Expect: probe.Expect2xx, IntervalSeconds: 30, FailAfter: 3}
	if st := statusOf(opened(only2xx), &probe.HostLatest{Attempts: attempts(200, 302)}, now); !st.LastFailureAt.Equal(now) {
		t.Errorf("只认 2xx 时 3xx 算失败：%v", st.LastFailureAt)
	}
	if st := statusOf(opened(def), nil, now); !st.LastFailureAt.IsZero() || st.Known {
		t.Errorf("没有结果：%+v", st)
	}
}

func TestBuildCert(t *testing.T) {
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	day := 24 * time.Hour
	expiring := buildCert(&probe.HostLatest{CertNotAfter: at(5 * day), CertNotAfterMin: at(5*day - time.Minute)}, now)
	if expiring.DaysLeft != 5 || expiring.Renewing || !expiring.Expiring {
		t.Errorf("5 天、没续：%+v", expiring)
	}
	renewed := buildCert(&probe.HostLatest{CertNotAfter: at(90 * day), CertNotAfterMin: at(2 * day)}, now)
	if !renewed.Renewing || renewed.Expiring {
		t.Errorf("续过了：%+v", renewed)
	}
	if buildCert(&probe.HostLatest{}, now) != nil {
		t.Error("没拿到证书为 nil")
	}
	it := buildItem(opened(probe.DefaultTarget("a.example.com")), &probe.HostLatest{Attempts: attempts(200), CertNotAfter: at(3 * day), CertNotAfterMin: at(3 * day)}, nil, now)
	if it.Tag != model.ProbeTagCertExpiring {
		t.Errorf("打得开但证书快到期：%s", it.Tag)
	}
}

func TestBuildBars(t *testing.T) {
	step := 30 * time.Minute
	last := now.Truncate(step)
	b := func(d time.Duration, n, c2, c3 int64) probe.Bucket {
		return probe.Bucket{At: last.Add(-d).Format(time.RFC3339), Count: n, Class2: c2, Class3: c3}
	}
	bars := buildBars([]probe.Bucket{b(0, 60, 60, 0), b(step, 60, 30, 0), b(2*step, 60, 0, 60)}, opened(probe.Target{Expect: probe.Expect2xx}), now)
	if len(bars) != model.ProbeBarCount || bars[47].From != last.Format(time.RFC3339) {
		t.Fatalf("48 格、最后一格是现在这半小时：%v", bars[47])
	}
	if bars[47].State != model.ProbeBarOK || bars[46].State != model.ProbeBarPartial || bars[45].State != model.ProbeBarDown || bars[0].State != model.ProbeBarNone {
		t.Errorf("状态：%v %v %v %v", bars[47], bars[46], bars[45], bars[0])
	}
	if s := buildBars([]probe.Bucket{b(0, 60, 0, 60)}, opened(probe.Target{Expect: probe.Expect2xx3xx}), now); s[47].State != model.ProbeBarOK {
		t.Errorf("期望 2xx_3xx 时 3xx 算打得开：%v", s[47])
	}
}

type fakeRepo struct {
	rows map[string]*database.ProbeTarget
	err  error
}

func (f *fakeRepo) List(context.Context, string) ([]*database.ProbeTarget, error) {
	out := []*database.ProbeTarget{}
	for _, r := range f.rows {
		out = append(out, r)
	}
	return out, f.err
}
func (f *fakeRepo) Upsert(_ context.Context, t *database.ProbeTarget) error {
	f.rows[t.Host] = t
	return nil
}

// fakeOpened 库里记过的第一次打开成功的时刻
type fakeOpened map[string]time.Time

func (f fakeOpened) List(context.Context, string) (map[string]time.Time, error) {
	out := map[string]time.Time{}
	for h, at := range f {
		out[h] = at
	}
	return out, nil
}

func (f fakeOpened) Save(_ context.Context, _ string, openedAt map[string]time.Time) error {
	for h, at := range openedAt {
		f[h] = at
	}
	return nil
}

type fakeRoutes []string

func (f fakeRoutes) GetAllRouteMappings(context.Context, string) ([]*database.SLORouteMapping, error) {
	out := []*database.SLORouteMapping{}
	for _, d := range f {
		out = append(out, &database.SLORouteMapping{Domain: d})
	}
	return out, nil
}

type fakeCmds struct {
	calls       int
	actions     []string
	fail        string
	latestSince string // 最近几次那条查询的回看
	// 以下非空时替代默认的返回
	latest      []probe.HostLatest
	series      []probe.HostBuckets
	opened      []probe.FirstOpened // 历史里各域名第一次打开成功
	lastFailure []probe.Attempt
	bars        []probe.HostBuckets
	failSub     string         // 只让这个子动作失败（旧版 Agent 不认得的子动作）
	params      map[string]any // 最近一条 last_failure 的参数
	openedSince []string       // 每一条 first_opened 的回看
}

func (f *fakeCmds) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	f.calls++
	sub, _ := req.Params["sub_action"].(string)
	f.actions = append(f.actions, sub)
	if sub == command.ProbesLatest {
		f.latestSince, _ = req.Params["since"].(string)
	}
	if f.fail != "" {
		return &command.Result{Success: false, Code: f.fail, Error: "clickhouse down"}, nil
	}
	if f.failSub != "" && sub == f.failSub {
		return &command.Result{Success: false, Code: command.CodeInvalidParams, Error: "unknown sub_action"}, nil
	}
	if req.Action != command.ActionQueryProbes || req.Source != command.SourceWeb {
		return nil, errors.New("wrong command")
	}
	var out any
	switch sub {
	case command.ProbesLatest:
		out = []probe.HostLatest{{Host: "shop.example.com", Attempts: attempts(200), TotalMs: 180, Phases: probe.Phases{DNS: 12}}}
		if f.latest != nil {
			out = f.latest
		}
	case command.ProbesSeries:
		out = f.series
	case command.ProbesLastFailure:
		f.params = req.Params
		out = f.lastFailure
	case command.ProbesFirstOpened:
		since, _ := req.Params["since"].(string)
		f.openedSince = append(f.openedSince, since)
		out = f.opened
	case command.ProbesBars:
		out = []probe.HostBuckets{{Host: "shop.example.com", Buckets: []probe.Bucket{{At: now.Truncate(30 * time.Minute).Format(time.RFC3339), Count: 60, Class2: 60}}}}
		if f.bars != nil {
			out = f.bars
		}
	}
	b, _ := json.Marshal(out)
	return &command.Result{Success: true, Output: string(b)}, nil
}

func newTestService(cmds CommandRunner) (*Service, *fakeRepo) {
	repo := &fakeRepo{rows: map[string]*database.ProbeTarget{}}
	s := NewProbeService(repo, fakeOpened{}, fakeRoutes{"shop.example.com", "*.example.com", "api.example.com"}, cmds, nil)
	s.now = func() time.Time { return now }
	return s, repo
}

func TestList(t *testing.T) {
	cmds := &fakeCmds{}
	s, _ := newTestService(cmds)
	l, err := s.List(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Items) != 2 || l.Items[0].Host != "api.example.com" || l.Items[1].Host != "shop.example.com" {
		t.Fatalf("路由里的域名都列（去掉通配），没有结果的也列：%+v", l.Items)
	}
	if l.Items[0].State != model.ProbeStateUnknown || l.Items[1].State != model.ProbeStateOK || l.Items[1].Last.TotalMs != 180 || l.Items[1].Bars[47].State != model.ProbeBarOK {
		t.Errorf("状态：%+v", l.Items)
	}
	calls := cmds.calls
	if _, err := s.List(context.Background(), "c1"); err != nil || cmds.calls != calls {
		t.Errorf("缓存期内不再发指令：%d → %d", calls, cmds.calls)
	}
	st, err := s.ProbeStatuses(context.Background(), "c1")
	if err != nil || len(st) != 1 || !st[0].Known || st[0].Down {
		t.Errorf("检测用的状态只列有结果的：%+v %v", st, err)
	}

	failing, _ := newTestService(&fakeCmds{fail: command.CodeNotConfigured})
	var qe *AgentQueryError
	if _, err := failing.List(context.Background(), "c1"); !errors.As(err, &qe) || qe.Code != command.CodeNotConfigured {
		t.Errorf("Agent 查询失败带类别：%v", err)
	}
	noCmds, _ := newTestService(nil)
	if l, err := noCmds.List(context.Background(), "c1"); err != nil || len(l.Items) != 2 {
		t.Errorf("没接指令通道时只有配置：%+v %v", l, err)
	}
}

func TestSetConfig(t *testing.T) {
	s, repo := newTestService(nil)
	str := func(v string) *string { return &v }
	num := func(v int) *int { return &v }
	ok := model.ProbeConfigInput{ClusterID: "c1", Path: str("/healthz"), Expect: str(probe.Expect2xx3xx), IntervalSeconds: num(60), FailAfter: num(5)}
	v, err := s.SetConfig(context.Background(), "API.example.com", ok, "alice")
	if err != nil || !v.Configured || v.Host != "api.example.com" || repo.rows["api.example.com"].UpdatedBy != "alice" {
		t.Fatalf("保存：%+v %v", v, err)
	}
	cfg, err := s.Config(context.Background(), "c1")
	if err != nil || len(cfg.Items) != 2 || !cfg.Items[0].Configured || cfg.Items[1].Configured || cfg.Items[0].Path != "/healthz" {
		t.Errorf("配置列表：%+v %v", cfg, err)
	}
	if ts, _ := s.Targets(context.Background(), "c1"); len(ts) != 1 || ts[0].FailAfter != 5 {
		t.Errorf("Agent 只拉配置过的：%+v", ts)
	}

	if _, err := s.SetConfig(context.Background(), "evil.example.net", ok, "alice"); !errors.Is(err, model.ErrProbeHostUnknown) {
		t.Errorf("路由里没有的域名：%v", err)
	}
	missing := ok
	missing.FailAfter = nil
	if _, err := s.SetConfig(context.Background(), "api.example.com", missing, "alice"); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("缺字段不落成零值：%v", err)
	}
	bad := ok
	bad.Path = str("//evil.example.net/")
	if _, err := s.SetConfig(context.Background(), "api.example.com", bad, "alice"); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("路径不能换主机：%v", err)
	}
}

func TestSeries(t *testing.T) {
	s, _ := newTestService(&fakeCmds{})
	if _, err := s.Series(context.Background(), "c1", "shop.example.com", "2d"); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("不认识的窗口：%v", err)
	}
	if _, err := s.Series(context.Background(), "c1", "shop.example.com:443", ""); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("域名带端口：%v", err)
	}
	got, err := s.Series(context.Background(), "c1", "shop.example.com", "")
	if err != nil || got.Window != DefaultSeriesWindow || got.BucketSeconds != 1800 {
		t.Errorf("默认窗口：%+v %v", got, err)
	}
}

// 回看要够判出最慢那个域名的连续失败门槛：5 分钟一次、连续 5 次 → 至少 30 分钟（门槛 + 1 次）
func TestLatestLookbackCoversFailAfter(t *testing.T) {
	cmds := &fakeCmds{}
	s, repo := newTestService(cmds)
	repo.rows["api.example.com"] = &database.ProbeTarget{ClusterID: "c1", Host: "api.example.com", Path: "/", Expect: probe.DefaultExpect, IntervalSeconds: 300, FailAfter: 5}
	if _, err := s.ProbeStatuses(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	d, err := command.ParseSince(cmds.latestSince)
	if err != nil || d < 30*time.Minute {
		t.Errorf("回看 %q（%v），要至少 30 分钟", cmds.latestSince, err)
	}

	quick := &fakeCmds{}
	s2, _ := newTestService(quick)
	if _, err := s2.ProbeStatuses(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	if d, _ := command.ParseSince(quick.latestSince); d != latestSince {
		t.Errorf("都是默认配置时回看 %v", d)
	}
}

// 故障链外部一环的证据：最近几次（按这个域名的期望判打没打得开）、最近一次的耗时、证书；没有结果的域名只有空的几次
func TestProbeHost(t *testing.T) {
	s, _ := newTestService(&fakeCmds{})
	got, err := s.ProbeHost(context.Background(), "c1", "shop.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got.Host != "shop.example.com" || len(got.Attempts) != 1 || !got.Attempts[0].OK || got.Attempts[0].StatusCode != 200 {
		t.Errorf("最近几次：%+v", got.Attempts)
	}
	if got.Last == nil || got.Last.TotalMs != 180 || got.Last.PhasesMs.DNS != 12 {
		t.Errorf("最近一次的耗时：%+v", got.Last)
	}
	none, err := s.ProbeHost(context.Background(), "c1", "api.example.com")
	if err != nil || len(none.Attempts) != 0 || none.Last != nil || none.Cert != nil {
		t.Errorf("没有结果：%+v %v", none, err)
	}
	if _, err := s.ProbeHost(context.Background(), "c1", "bad host"); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("域名不合格：%v", err)
	}
}

type fakeSnaps struct{ snap *cluster.ClusterSnapshot }

func (f fakeSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return f.snap, nil }

// Agent 没配 OTLP 出口：探测照跑、结果发不出去，列表带上原因（页面说缺什么，不只是每行「没有数据」）
func TestList_ProbeExportReason(t *testing.T) {
	for _, c := range []struct {
		snap *cluster.ClusterSnapshot
		want string
	}{
		{&cluster.ClusterSnapshot{ProbeExport: cluster.ProbeExportNone}, model.ProbeReasonNoOTLPEndpoint},
		{&cluster.ClusterSnapshot{ProbeExport: cluster.ProbeExportOTLP}, ""},
		{&cluster.ClusterSnapshot{}, ""}, // 旧版 Agent 不报：不下结论
		{nil, ""},
	} {
		s, _ := newTestService(&fakeCmds{})
		s.snaps = fakeSnaps{snap: c.snap}
		l, err := s.List(context.Background(), "c1")
		if err != nil {
			t.Fatal(err)
		}
		if l.Reason != c.want {
			t.Errorf("%+v：%q，want %q", c.snap, l.Reason, c.want)
		}
	}
}

// 一个域名打开哪个地址、怎样算没打开（调查的上下文写检测目标用）：配置过的取库里的，否则默认值；
// 没人填过、也没打开成功过的，4xx 不算没打开
func TestProbeCriteria(t *testing.T) {
	s, repo := newTestService(nil)
	repo.rows["api.example.com"] = &database.ProbeTarget{ClusterID: "c1", Host: "api.example.com", Path: "/healthz", Expect: probe.Expect2xx, IntervalSeconds: 60, FailAfter: 5}
	got, err := s.ProbeCriteria(context.Background(), "c1", "api.example.com")
	if err != nil || got.Path != "/healthz" || got.Expect != probe.Expect2xx || got.FailAfter != 5 || got.IntervalSeconds != 60 || !got.Configured || got.ClientErrorUnverified {
		t.Errorf("配置过的：%+v %v", got, err)
	}
	if got, err := s.ProbeCriteria(context.Background(), "c1", "shop.example.com"); err != nil || got.Target != probe.DefaultTarget("shop.example.com") || got.Configured || !got.ClientErrorUnverified {
		t.Errorf("没配置过的：%+v %v", got, err)
	}
	repo.err = errors.New("db down")
	if _, err := s.ProbeCriteria(context.Background(), "c1", "shop.example.com"); err == nil {
		t.Error("读不出配置要报错（⛔ 不当成默认值）")
	}
}

// 认不认得这个域名：路由里的、配置过的认得；别的不认得
func TestProbeHostKnown(t *testing.T) {
	s, repo := newTestService(nil)
	repo.rows["old.example.com"] = &database.ProbeTarget{ClusterID: "c1", Host: "old.example.com", Path: "/", Expect: probe.DefaultExpect, IntervalSeconds: 30, FailAfter: 3}
	for host, want := range map[string]bool{"shop.example.com": true, "old.example.com": true, "nowhere.example.com": false} {
		if got, err := s.ProbeHostKnown(context.Background(), "c1", host); err != nil || got != want {
			t.Errorf("%s：%v %v", host, got, err)
		}
	}
}

// 证据里带这个域名生效的配置、现在的状态与连续失败几次（与探测页同一个判断）
func TestProbeHost_TargetAndState(t *testing.T) {
	s, _ := newTestService(&fakeCmds{})
	got, err := s.ProbeHost(context.Background(), "c1", "shop.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if got.Criteria.Target != probe.DefaultTarget("shop.example.com") || got.State != model.ProbeStateOK || got.ConsecutiveFailures != 0 {
		t.Errorf("配置与状态：%+v", got)
	}
	none, _ := s.ProbeHost(context.Background(), "c1", "api.example.com")
	if none.State != model.ProbeStateUnknown {
		t.Errorf("没有结果：%s", none.State)
	}
}

// 按时长选格宽：与探测页曲线的几档同一张表（格数都在 Agent 的上限内）
func TestSeriesBucketFor(t *testing.T) {
	for span, want := range map[time.Duration]time.Duration{
		5 * time.Minute: time.Minute, time.Hour: time.Minute, 2 * time.Hour: 5 * time.Minute, 6 * time.Hour: 5 * time.Minute,
		24 * time.Hour: 30 * time.Minute, 3 * 24 * time.Hour: 3 * time.Hour, 7 * 24 * time.Hour: 3 * time.Hour,
	} {
		if got := SeriesBucketFor(span); got != want {
			t.Errorf("%v：%v，want %v", span, got, want)
		}
	}
}

// 一格的状态：与状态条同一个判断
func TestPointState(t *testing.T) {
	for _, c := range []struct {
		count, failed, unverified int64
		want                      string
	}{{0, 0, 0, model.ProbeBarNone}, {10, 0, 0, model.ProbeBarOK}, {10, 3, 0, model.ProbeBarPartial}, {10, 10, 0, model.ProbeBarDown},
		{10, 0, 10, model.ProbeBarUnverified}, {10, 0, 2, model.ProbeBarUnverified}, {10, 2, 8, model.ProbeBarPartial}} {
		if got := PointState(c.count, c.failed, c.unverified); got != c.want {
			t.Errorf("%d/%d/%d：%s，want %s", c.failed, c.unverified, c.count, got, c.want)
		}
	}
}

// 被连带对象读的探测结果：只给最近一次 ProbeStatuses 读到的（有结果的域名 → 连续失败次数），太旧或没读过时没取到；读它不发指令
func TestRecentProbeFailures(t *testing.T) {
	cmds := &fakeCmds{}
	s, _ := newTestService(cmds)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return t0 }
	if _, ok := s.RecentProbeFailures("c1", time.Minute); ok {
		t.Fatal("没读过：没取到")
	}
	if _, err := s.ProbeStatuses(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	calls := cmds.calls
	got, ok := s.RecentProbeFailures("c1", time.Minute)
	if !ok || len(got) != 1 || got["shop.example.com"] != 0 || cmds.calls != calls {
		t.Errorf("最近一次读到的：%v %v（指令 %d → %d）", got, ok, calls, cmds.calls)
	}
	s.now = func() time.Time { return t0.Add(2 * time.Minute) }
	if _, ok := s.RecentProbeFailures("c1", time.Minute); ok {
		t.Error("太旧：没取到")
	}
}
