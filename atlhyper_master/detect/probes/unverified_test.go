package probes

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

const shop = "shop.example.com"

// spaced 新 → 旧，每 30 秒一次
func spaced(codes ...int) []probe.Attempt {
	out := attempts(codes...)
	for i := range out {
		out[i].At = now.Add(-time.Duration(i) * 30 * time.Second).Format(time.RFC3339)
	}
	return out
}

func latestOf(as []probe.Attempt) []probe.HostLatest {
	return []probe.HostLatest{{Host: shop, Attempts: as}}
}

func statusNow(t *testing.T, s *Service) model.ProbeHostStatus {
	t.Helper()
	got, err := s.ProbeStatuses(context.Background(), "c1")
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	return got[0]
}

// 没人填过检查地址的入口：只有「从来没打开成功过、又有回应（4xx）」的不算打不开；其余照旧
func TestStatuses_Unconfigured(t *testing.T) {
	openedBefore := []probe.FirstOpened{{Host: shop, At: now.Add(-50 * time.Hour).Format(time.RFC3339)}}
	for _, c := range []struct {
		name     string
		history  []probe.FirstOpened
		attempts []probe.Attempt
		down     bool
		failures int
	}{
		{"从来没打开过、首页回 404", nil, spaced(404, 404, 404, 404), false, 0},
		{"从来没打开过、首页要登录（401）", nil, spaced(401, 401, 401, 401), false, 0},
		{"从来没打开过、5xx", nil, spaced(503, 503, 503), true, 3},
		{"从来没打开过、没有回应", nil, spaced(0, 0, 0), true, 3},
		{"原来回 404，后来没有回应", nil, spaced(0, 0, 0, 404, 404), true, 3},
		{"没有回应过，现在又回 404", nil, spaced(404, 0, 0, 0), false, 0},
		{"以前打开过、现在 404（历史里查到）", openedBefore, spaced(404, 404, 404), true, 3},
		{"以前打开过、现在 404（最近几次里看到）", nil, spaced(404, 404, 404, 200), true, 3},
	} {
		s, _ := newTestService(&fakeCmds{latest: latestOf(c.attempts), opened: c.history})
		st := statusNow(t, s)
		if !st.Known || st.Down != c.down || st.ConsecutiveFailures != c.failures {
			t.Errorf("%s：%+v", c.name, st)
		}
	}
}

// 没有回应过、现在又回 404 的：最近一次失败与恢复的时刻照给（恢复计时靠它们）
func TestStatuses_AnsweringAgainIsRecovery(t *testing.T) {
	s, _ := newTestService(&fakeCmds{latest: latestOf(spaced(404, 404, 0, 0, 0))})
	st := statusNow(t, s)
	if !st.LastFailureAt.Equal(now.Add(-60*time.Second)) || !st.RecoveredAt.Equal(now.Add(-30*time.Second)) {
		t.Errorf("最近一次失败 -60s、恢复 -30s：%v %v", st.LastFailureAt, st.RecoveredAt)
	}
}

// 有人填过检查地址的入口，4xx 照旧算打不开；刚改过地址、还没按新地址打过时先不下结论（不能拿旧地址的 404 开事件）
func TestStatuses_Configured(t *testing.T) {
	at := func(path string, codes ...int) []probe.Attempt {
		out := spaced(codes...)
		for i := range out {
			out[i].Path = path
		}
		return out
	}
	for _, c := range []struct {
		name     string
		attempts []probe.Attempt
		known    bool
		down     bool
		state    string
		tag      string
	}{
		{"新地址 404", at("/healthz", 404, 404, 404), true, true, model.ProbeStateDown, model.ProbeTagUnreachable},
		{"新地址打得开", append(at("/healthz", 200), at("/", 404, 404, 404)...), true, false, model.ProbeStateOK, model.ProbeTagReachable},
		{"还没按新地址打过", at("/", 404, 404, 404), false, false, model.ProbeStateUnknown, model.ProbeTagAwaiting},
		{"新地址刚失败一次", append(at("/healthz", 404), at("/", 404, 404, 404)...), true, false, model.ProbeStateFailing, model.ProbeTagFailing},
	} {
		s, repo := newTestService(&fakeCmds{latest: latestOf(c.attempts)})
		repo.rows[shop] = &database.ProbeTarget{ClusterID: "c1", Host: shop, Path: "/healthz", Expect: probe.DefaultExpect,
			IntervalSeconds: 30, FailAfter: 3, UpdatedAt: now.Add(-10 * time.Minute)}
		if st := statusNow(t, s); st.Known != c.known || st.Down != c.down {
			t.Errorf("%s：%+v", c.name, st)
		}
		l, err := s.List(context.Background(), "c1")
		if err != nil {
			t.Fatal(err)
		}
		if it := l.Items[len(l.Items)-1]; it.Host != shop || it.State != c.state || it.Tag != c.tag {
			t.Errorf("%s：%+v", c.name, it)
		}
	}
}

// 页面、曲线、证据三处与检测同一个说法：不算没打开，另记成「不知道好不好」
func TestUnverified_SameEverywhere(t *testing.T) {
	half := now.Truncate(30 * time.Minute)
	cmds := &fakeCmds{latest: latestOf(spaced(404, 404, 404)),
		series: []probe.HostBuckets{{Host: shop, Buckets: []probe.Bucket{
			{At: half.Add(-time.Hour).Format(time.RFC3339), Count: 60, Class4: 60},
			{At: half.Format(time.RFC3339), Count: 20, Class4: 17, Class5: 2, Errors: 1},
		}}},
		lastFailure: []probe.Attempt{{At: now.Add(-5 * time.Minute).Format(time.RFC3339), Path: "/", StatusCode: 503}},
	}
	s, _ := newTestService(cmds)
	l, err := s.List(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	it := l.Items[1]
	if it.State != model.ProbeStateUnverified || it.Tag != model.ProbeTagUnverified || it.ConsecutiveFailures != 0 || it.Last == nil || it.Last.StatusCode != 404 {
		t.Errorf("列表：%+v", it)
	}
	series, err := s.Series(context.Background(), "c1", shop, "24h")
	if err != nil {
		t.Fatal(err)
	}
	if series.Count != 80 || series.Failed != 3 || series.Unverified != 77 || series.Points[0].Failed != 0 || series.Points[0].Unverified != 60 {
		t.Errorf("曲线：%+v", series)
	}
	if series.LastFailure == nil || series.LastFailure.StatusCode != 503 || cmds.params["expect"] != probe.ExpectAnswered {
		t.Errorf("最近一次没打开的不能是 404：%+v %v", series.LastFailure, cmds.params)
	}
	ev, err := s.ProbeHost(context.Background(), "c1", shop)
	if err != nil {
		t.Fatal(err)
	}
	if ev.State != model.ProbeStateUnverified || ev.Attempts[0].OK || !ev.Attempts[0].Unverified || !ev.Criteria.ClientErrorUnverified || ev.Criteria.Configured {
		t.Errorf("证据：%+v", ev)
	}
	if fs, ok := s.RecentProbeFailures("c1", time.Minute); ok {
		t.Fatalf("还没读过：%v", fs)
	}
	statusNow(t, s)
	if fs, ok := s.RecentProbeFailures("c1", time.Minute); !ok || fs[shop] != 0 {
		t.Errorf("被连带对象读的：%v %v", fs, ok)
	}
}

// 状态条：从来没打开过时回 4xx 的格子不红；第一次打开成功（或填好检查地址）之后的 4xx 才算没打开，之前的不跟着变红
func TestBars_ClientErrorsBeforeFirstOpened(t *testing.T) {
	half := now.Truncate(30 * time.Minute)
	cell := func(ago int, ok, notFound int64) probe.Bucket {
		return probe.Bucket{At: half.Add(-time.Duration(ago) * 30 * time.Minute).Format(time.RFC3339), Count: ok + notFound, Class2: ok, Class4: notFound}
	}
	r := rule{target: probe.DefaultTarget(shop), verifiedFrom: half.Add(-50 * time.Minute)}
	bars := buildBars([]probe.Bucket{cell(3, 0, 60), cell(2, 30, 30), cell(1, 60, 0), cell(0, 0, 20)}, r, now)
	got := fmt.Sprint(bars[44].State, " ", bars[45].State, " ", bars[46].State, " ", bars[47].State)
	if got != "unverified unverified ok down" {
		t.Errorf("四格：%s", got)
	}
}

// 第一次打开成功的时刻记进库：历史整段只看一次，之后靠最近几次接着看；断了一阵只补查断掉的那一段
func TestFirstOpened_RecordedAndHistoryReadOnce(t *testing.T) {
	cmds := &fakeCmds{latest: latestOf(spaced(404, 404, 404))}
	s, _ := newTestService(cmds)
	saved := s.opened.(fakeOpened)
	at := now
	s.now = func() time.Time { return at }
	for range 5 {
		statusNow(t, s)
		at = at.Add(time.Minute)
	}
	if len(cmds.openedSince) != 1 || cmds.openedSince[0] != command.MaxProbeSince.String() {
		t.Fatalf("一直接着看时历史只查一次、整段：%v", cmds.openedSince)
	}
	at = at.Add(2 * time.Hour)
	cmds.opened = []probe.FirstOpened{{Host: shop, At: now.Add(time.Hour).Format(time.RFC3339)}}
	if st := statusNow(t, s); !st.Known {
		t.Errorf("%+v", st)
	}
	if len(cmds.openedSince) != 2 || cmds.openedSince[1] != "2h6m0s" {
		t.Errorf("断了两小时：补查这一段再往前多查一点：%v", cmds.openedSince)
	}
	if !saved[shop].Equal(now.Add(time.Hour)) {
		t.Errorf("查到的记进库：%v", saved)
	}
}

// 库里记过第一次打开成功：历史过了保留期、主控重启都不影响，404 照旧算打不开，也不再查历史
func TestFirstOpened_RememberedPastRetention(t *testing.T) {
	cmds := &fakeCmds{latest: latestOf(spaced(404, 404, 404))}
	s, _ := newTestService(cmds)
	s.opened.(fakeOpened)[shop] = now.Add(-30 * 24 * time.Hour)
	if st := statusNow(t, s); !st.Down || len(cmds.openedSince) != 0 {
		t.Errorf("%+v，查了历史 %v", st, cmds.openedSince)
	}
}

// 历史读不到：先不下结论（没有读数，既不开事件也不算恢复），读不到太久就照没打开算；没有回应的不等历史
func TestFirstOpened_HistoryUnreadable(t *testing.T) {
	broken := func(as []probe.Attempt) *Service {
		s, _ := newTestService(&failingHistory{fakeCmds: fakeCmds{latest: latestOf(as)}})
		return s
	}
	s := broken(spaced(404, 404, 404))
	at := now
	s.now = func() time.Time { return at }
	if st := statusNow(t, s); st.Known || st.Down {
		t.Errorf("刚开始读不到：%+v", st)
	}
	at = at.Add(historyGrace + time.Minute)
	if st := statusNow(t, s); !st.Known || !st.Down {
		t.Errorf("一直读不到：照没打开算 %+v", st)
	}
	if st := statusNow(t, broken(spaced(0, 0, 0))); !st.Down {
		t.Errorf("没有回应的不等历史：%+v", st)
	}

	// 旧版 Agent 不认得这个查询：照旧判，也不每轮都去问
	old := &fakeCmds{latest: latestOf(spaced(404, 404, 404)), failSub: command.ProbesFirstOpened}
	s2, _ := newTestService(old)
	statusNow(t, s2)
	if st := statusNow(t, s2); !st.Down {
		t.Errorf("旧版 Agent：%+v", st)
	}
	asked := 0
	for _, a := range old.actions {
		if a == command.ProbesFirstOpened {
			asked++
		}
	}
	if asked != 1 {
		t.Errorf("旧版 Agent 只问一次，问了 %d 次", asked)
	}
}

// failingHistory 只有历史那条查询失败（ClickHouse 忙）
type failingHistory struct {
	fakeCmds
	bars bool // 按格的历史也查不到
}

func (f *failingHistory) ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, d time.Duration) (*command.Result, error) {
	if sub := req.Params["sub_action"]; sub == command.ProbesFirstOpened || f.bars && sub == command.ProbesBars {
		return nil, errors.New("等结果超时")
	}
	return f.fakeCmds.ExecuteCommandSync(ctx, req, d)
}

// 按 http 打的入口没有证书：回看期里记下过的（改打 http 之前 443 上那张默认证书）不拿来报到期；不带方式的旧结果照旧
func TestCert_PlainHTTPHasNone(t *testing.T) {
	for _, c := range []struct {
		scheme string
		want   string
		cert   bool
	}{{probe.SchemeHTTP, probe.SchemeHTTP, false}, {probe.SchemeHTTPS, probe.SchemeHTTPS, true}, {"", probe.SchemeHTTPS, true}} {
		as := spaced(200, 200)
		as[0].Scheme = c.scheme
		l := &probe.HostLatest{Host: shop, Attempts: as, CertNotAfter: now.Add(48 * time.Hour).Format(time.RFC3339)}
		it := buildItem(opened(probe.DefaultTarget(shop)), l, nil, now)
		st := statusOf(opened(probe.DefaultTarget(shop)), l, now)
		if it.Last.Scheme != c.want || (it.Cert != nil) != c.cert || st.CertKnown != c.cert || (it.Tag == model.ProbeTagCertExpiring) != c.cert {
			t.Errorf("%q：%+v 证书 %+v 检测 %+v", c.scheme, it.Last, it.Cert, st)
		}
	}
}
