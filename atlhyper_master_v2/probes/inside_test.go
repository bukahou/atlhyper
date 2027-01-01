package probes

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// 从集群里面打自己的域名：路由器不支持绕回来时连不上，从外面访问却是好的

type fakeOutside struct {
	rows map[string]*database.ProbeOutside
}

func (f *fakeOutside) List(context.Context, string) (map[string]*database.ProbeOutside, error) {
	return f.rows, nil
}
func (f *fakeOutside) Save(_ context.Context, row *database.ProbeOutside) error {
	f.rows[row.Host] = row
	return nil
}
func (f *fakeOutside) Delete(_ context.Context, _, host string) error {
	delete(f.rows, host)
	return nil
}

// refused 新 → 旧，每分钟一次，都没收到回应
func refused(errorType string, n int) []probe.Attempt {
	out := make([]probe.Attempt, n)
	for i := range out {
		out[i] = probe.Attempt{At: now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339), ErrorType: errorType}
	}
	return out
}

func insideService(opened fakeOpened, attempts []probe.Attempt) (*Service, *fakeOutside) {
	s, _ := newTestService(&fakeCmds{latest: []probe.HostLatest{{Host: "shop.example.com", Attempts: attempts}}, opened: []probe.FirstOpened{}, bars: []probe.HostBuckets{}})
	if opened != nil {
		s.opened = opened
	}
	outside := &fakeOutside{rows: map[string]*database.ProbeOutside{}}
	return s.WithReach(fakeOpened{}, outside), outside
}

func oneStatus(t *testing.T, s *Service) model.ProbeHostStatus {
	t.Helper()
	list, err := s.ProbeStatuses(context.Background(), "c1")
	if err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	return list[0]
}

// 从来没从里面打开成功过、一直连不上：不算打不开，要人看一眼
func TestInside_NeverOpened(t *testing.T) {
	for _, errorType := range []string{probe.ErrorConnect, probe.ErrorTimeout} {
		s, _ := insideService(nil, refused(errorType, 5))
		st := oneStatus(t, s)
		if !st.Known || st.Down || st.ConsecutiveFailures != 0 || !st.InsideBlocked || st.OutsideConfirmed != nil || !st.LastFailureAt.IsZero() {
			t.Errorf("%s：%+v", errorType, st)
		}
		l, err := s.List(context.Background(), "c1")
		if err != nil || l.Items[1].State != model.ProbeStateInsideBlocked || l.Items[1].Tag != model.ProbeTagInsideBlocked {
			t.Errorf("%s：页面上 %+v %v", errorType, l.Items[1], err)
		}
	}
	// 历史里有没有过回应，查过一次就记住，不每轮都去查
	cmds := &fakeCmds{latest: latestOf(refused(probe.ErrorConnect, 5)), opened: []probe.FirstOpened{}, bars: []probe.HostBuckets{}}
	again, _ := newTestService(cmds)
	again.WithReach(fakeOpened{}, &fakeOutside{})
	oneStatus(t, again)
	oneStatus(t, again)
	if n := strings.Count(strings.Join(cmds.actions, " "), command.ProbesBars); n != 1 {
		t.Errorf("查了 %d 次历史", n)
	}
	s, _ := insideService(nil, refused(probe.ErrorConnect, probe.DefaultFail-1))
	if st := oneStatus(t, s); st.InsideBlocked || st.Down {
		t.Errorf("才失败两次，还不用人看：%+v", st)
	}
}

// 别的失败照旧算打不开：域名解析不了、证书不对、回 5xx，外面看也一样
func TestInside_OtherFailuresStillCount(t *testing.T) {
	for _, a := range [][]probe.Attempt{refused(probe.ErrorDNS, 5), refused(probe.ErrorTLS, 5), attempts(502, 502, 502, 502)} {
		s, _ := insideService(nil, a)
		if st := oneStatus(t, s); !st.Down || st.InsideBlocked {
			t.Errorf("%+v：%+v", a[0], st)
		}
	}
}

// 以前从里面打得开、现在连不上：真的坏了，照旧报
func TestInside_OpenedBefore(t *testing.T) {
	s, _ := insideService(fakeOpened{"shop.example.com": now.Add(-48 * time.Hour)}, refused(probe.ErrorConnect, 5))
	if st := oneStatus(t, s); !st.Down || st.InsideBlocked {
		t.Errorf("%+v", st)
	}
}

// 首页本来就回 404 的接口类服务：从来没「打开成功」过，但有过回应，连不上就是真的坏了。
// 坏得久了，最近几次里看不到那个 404 了，也记得
func TestInside_AnsweredBefore(t *testing.T) {
	was, cmds := attempts(404, 404, 404), &fakeCmds{opened: []probe.FirstOpened{}}
	s, _ := newTestService(cmds)
	answered := fakeOpened{}
	s.WithReach(answered, &fakeOutside{})
	cmds.latest = latestOf(was)
	oneStatus(t, s)
	if len(answered) != 1 {
		t.Fatalf("有过回应的没记下：%v", answered)
	}
	cmds2 := &fakeCmds{latest: latestOf(refused(probe.ErrorConnect, 8)), opened: []probe.FirstOpened{}}
	s, _ = newTestService(cmds2)
	s.WithReach(answered, &fakeOutside{})
	if st := oneStatus(t, s); !st.Down || st.InsideBlocked {
		t.Errorf("有过回应、后来连不上：%+v", st)
	}
}

// 升级上来时正好连不上的：从还留着的历史里查以前有没有过回应，查一次就记住
func TestInside_AnsweredInHistory(t *testing.T) {
	cmds := &fakeCmds{latest: latestOf(refused(probe.ErrorConnect, 8)), opened: []probe.FirstOpened{}} // 半小时一格的那份里有 2xx
	s, _ := newTestService(cmds)
	answered := fakeOpened{}
	s.WithReach(answered, &fakeOutside{})
	if st := oneStatus(t, s); !st.Down || len(answered) != 1 {
		t.Errorf("%+v，记下 %v", st, answered)
	}
}

// 有人确认过从外面打得开：以前打得开过的也不再报；从里面又打得开了，这次确认就作废
func TestInside_Confirmed(t *testing.T) {
	opened := fakeOpened{"shop.example.com": now.Add(-48 * time.Hour)}
	s, outside := insideService(opened, refused(probe.ErrorTimeout, 5))
	at := now.Add(-time.Hour)
	s.now = func() time.Time { return at }
	if err := s.ConfirmOutside(context.Background(), "c1", "shop.example.com", true, "alice"); err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return now }
	st := oneStatus(t, s)
	if st.Down || !st.InsideBlocked || st.OutsideConfirmed == nil || st.OutsideConfirmed.By != "alice" || st.OutsideConfirmed.At != at.Format(time.RFC3339) {
		t.Errorf("确认过的：%+v", st)
	}
	if l, _ := s.List(context.Background(), "c1"); l.Items[1].Tag != model.ProbeTagConfirmedOutside {
		t.Errorf("页面上的标签：%+v", l.Items[1])
	}

	s, outside = insideService(opened, append(attempts(200), refused(probe.ErrorTimeout, 4)[1:]...))
	outside.rows["shop.example.com"] = &database.ProbeOutside{ClusterID: "c1", Host: "shop.example.com", ConfirmedBy: "alice", ConfirmedAt: at}
	if st := oneStatus(t, s); st.InsideBlocked || st.Down || len(outside.rows) != 0 {
		t.Errorf("又打得开了：%+v，还留着 %d 条", st, len(outside.rows))
	}
}

// 确认与撤回：只能是这个集群路由里的域名
func TestConfirmOutside(t *testing.T) {
	s, outside := insideService(nil, refused(probe.ErrorConnect, 5))
	ctx := context.Background()
	if err := s.ConfirmOutside(ctx, "c1", "evil.example.net", true, "alice"); err != model.ErrProbeHostUnknown {
		t.Errorf("路由里没有的域名：%v", err)
	}
	if err := s.ConfirmOutside(ctx, "c1", "SHOP.example.com", true, "alice"); err != nil || outside.rows["shop.example.com"] == nil {
		t.Errorf("确认：%v %v", err, outside.rows)
	}
	if err := s.ConfirmOutside(ctx, "c1", "shop.example.com", false, "bob"); err != nil || len(outside.rows) != 0 {
		t.Errorf("撤回：%v %v", err, outside.rows)
	}
	if st := oneStatus(t, s); st.OutsideConfirmed != nil || !st.InsideBlocked {
		t.Errorf("撤回之后又要人看：%+v", st)
	}
}

// 以前打没打开过还没读到：先不下结论（主控刚起来时，一直绕不回来的域名不能先报一次）
func TestInside_HistoryNotReadYet(t *testing.T) {
	s, _ := newTestService(&failingHistory{fakeCmds: fakeCmds{latest: latestOf(refused(probe.ErrorConnect, 5))}, bars: true})
	s.WithReach(fakeOpened{}, &fakeOutside{})
	at := now
	s.now = func() time.Time { return at }
	if st := oneStatus(t, s); st.Known || st.Down {
		t.Errorf("%+v", st)
	}
	at = at.Add(historyGrace + time.Minute)
	if st := oneStatus(t, s); !st.Down {
		t.Errorf("一直读不到：照打不开算 %+v", st)
	}
}

// 状态条：一直绕不回来的画成不知道，不画成打不开
func TestInside_Bars(t *testing.T) {
	r := rule{target: probe.DefaultTarget("shop.example.com"), insideFrom: fromStart}
	if failed, unsure := r.countsOf(probe.Bucket{At: now.Format(time.RFC3339), Count: 10, Errors: 9, Class5: 1}); failed != 1 || unsure != 9 {
		t.Errorf("没打开 %d、不知道 %d", failed, unsure)
	}
	r.insideFrom = now
	if failed, unsure := r.countsOf(probe.Bucket{At: now.Add(-time.Hour).Format(time.RFC3339), Count: 10, Errors: 10}); failed != 10 || unsure != 0 {
		t.Errorf("确认之前的照原样：没打开 %d、不知道 %d", failed, unsure)
	}
}
