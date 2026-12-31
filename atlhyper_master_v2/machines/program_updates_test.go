package machines

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/machines/items/itemstest"
	"AtlHyper/atlhyper_master_v2/machines/updates"
	"AtlHyper/atlhyper_master_v2/machines/updates/updatestest"
	"AtlHyper/common/agentrelease"
	"AtlHyper/model_v3/machine"
)

const carriedBuilt = 1767088800

var onAMD64, onMac = machine.PlatformOf("", "amd64"), machine.PlatformOf(machine.SystemMac, "arm64")

// carrying 主控带着 v2（amd64），可以签过名
func carrying(t *testing.T, signed bool) *programStore {
	t.Helper()
	private, public, err := agentrelease.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := agentrelease.ParsePrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	p := newProgramStoreWith(t.TempDir(), func() agentrelease.Keys {
		keys, _ := agentrelease.ParseKeys("test " + public)
		return keys
	})
	release := agentrelease.Release{Version: "v2", OS: "linux", Arch: "amd64", Built: time.Unix(carriedBuilt, 0), Size: 1, SHA256: strings.Repeat("ab", 32)}
	if signed {
		if release, err = release.SignedWith(key); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.WriteFile(p.Path(onAMD64), []byte("x"), 0o644), os.WriteFile(p.ReleasePath(onAMD64), release.Encode(), 0o644)); err != nil {
		t.Fatal(err)
	}
	return p
}

// 与主控带着的比：谁新谁旧、能不能从网页换，不能时为什么
func TestCompareProgram(t *testing.T) {
	seen := time.Now()
	ready := func(change func(*Installed)) *Installed {
		in := &Installed{Revision: "ab", Program: "v1", Arch: "amd64", Built: carriedBuilt - 60, Updater: machine.UpdaterReady}
		change(in)
		return in
	}
	for name, tc := range map[string]struct {
		in     *Installed
		seen   time.Time
		signed bool
		state  ProgramState
		why    ProgramWhy
	}{
		"旧了":             {ready(func(*Installed) {}), seen, true, ProgramWeb, ""},
		"旧了，主控这一版没有签名":   {ready(func(*Installed) {}), seen, false, ProgramByCommand, WhyUnsigned},
		"旧了，安装时关掉了":      {ready(func(in *Installed) { in.Updater = machine.UpdaterOff }), seen, true, ProgramByCommand, WhyTurnedOff},
		"旧了，装的时候还没有那个服务": {ready(func(in *Installed) { in.Updater = "" }), seen, true, ProgramByCommand, WhyNoUpdater},
		"就是这一版":          {ready(func(in *Installed) { in.Program = "v2" }), seen, true, ProgramCurrent, ""},
		"同一个提交，名字不一样":    {ready(func(in *Installed) { in.Built = carriedBuilt }), seen, true, ProgramCurrent, ""},
		"比主控带着的还新":       {ready(func(in *Installed) { in.Built = carriedBuilt + 1 }), seen, true, ProgramNewer, ""},
		"本地编的":           {ready(func(in *Installed) { in.Built = 0 }), seen, true, ProgramUnknown, ""},
		"主控没有带这种架构":      {ready(func(in *Installed) { in.Arch = "arm64" }), seen, true, ProgramUnknown, ""},
		"Mac，主控没有带它用的":   {ready(func(in *Installed) { in.System, in.Arch = onMac.OS, onMac.Arch }), seen, true, ProgramUnknown, ""},
		"早先的几个官方程序":      {&Installed{Revision: "ab"}, seen, true, ProgramByCommand, WhyNoUpdater},
		"最早那一版":          {nil, seen, true, ProgramByCommand, WhyNoUpdater},
		"登记了还没装":         {nil, time.Time{}, true, ProgramUnknown, ""},
	} {
		s := &Service{programs: carrying(t, tc.signed), now: time.Now}
		m := Machine{Installed: tc.in, LastSeenAt: tc.seen}
		if state, why := s.CompareProgram(m); state != tc.state || why != tc.why {
			t.Errorf("%s：%s %s", name, state, why)
		}
		if s.CanUpdate(m) != (tc.state == ProgramWeb) {
			t.Errorf("%s：能不能叫它换说反了", name)
		}
	}
	s := &Service{programs: carrying(t, true), now: func() time.Time { return seen }}
	for name, m := range map[string]Machine{"没有声音": {LastSeenAt: seen, SilentSince: seen}, "好一会儿没有收到": {LastSeenAt: seen.Add(-onlineWithin - time.Second)}} {
		m.Installed = ready(func(*Installed) {})
		if s.CanUpdate(m) {
			t.Errorf("%s的也叫它换", name)
		}
	}
	forMac := carrying(t, true) // 带着 Mac 用的那一份：Mac 照它比，别的照旧
	content, _ := os.ReadFile(forMac.ReleasePath(onAMD64))
	if err := errors.Join(os.WriteFile(forMac.Path(onMac), []byte("x"), 0o644), os.WriteFile(forMac.ReleasePath(onMac), content, 0o644)); err != nil {
		t.Fatal(err)
	}
	s.programs = forMac
	for arch, want := range map[string]ProgramState{"arm64": ProgramWeb, "amd64": ProgramUnknown} {
		if state, _ := s.CompareProgram(Machine{Installed: ready(func(in *Installed) { in.System, in.Arch = onMac.OS, arch }), LastSeenAt: seen}); state != want {
			t.Errorf("%s 的 Mac：%s，要 %s", arch, state, want)
		}
	}
	forMac.releases = func() map[machine.Platform]Carried {
		return map[machine.Platform]Carried{onAMD64: {Version: "v2"}, onMac: {Version: "mac-2"}}
	}
	if own, other := s.versionFor(Machine{Installed: &Installed{System: onMac.OS, Arch: onMac.Arch}}), s.versionFor(Machine{}); own != "mac-2" || other != "v2" {
		t.Errorf("告诉 Mac 的是 %s，告诉还不知道是什么机器的是 %s", own, other)
	}
	bare := &Service{programs: newProgramStore(t.TempDir()), now: time.Now}
	if state, _ := bare.CompareProgram(Machine{Installed: &Installed{Revision: "ab"}, LastSeenAt: seen}); state != ProgramUnknown {
		t.Errorf("主控什么都没有带：%s", state)
	}
}

// 没有发布说明、写坏了的，签名不是信得过的：照样说得出哪一版，不能从网页更新
func TestPrograms_ReleaseFile(t *testing.T) {
	good := carrying(t, true)
	if c, ok := good.Any(); !ok || !c.Signed || c.Version != "v2" || good.Version() != "v2" {
		t.Errorf("%+v", c)
	}
	content, _ := os.ReadFile(good.ReleasePath(onAMD64))
	for name, text := range map[string]string{"改过": strings.Replace(string(content), "version=v2", "version=v3", 1), "写坏了": "hello"} {
		p := carrying(t, true)
		if err := os.WriteFile(p.ReleasePath(onAMD64), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if c, ok := p.Any(); !ok || c.Signed || c.Version == "" {
			t.Errorf("%s：%+v", name, c)
		}
	}
	bare := carrying(t, true)
	_ = os.Remove(bare.ReleasePath(onAMD64))
	if c, ok := bare.Any(); !ok || c.Signed || !c.Built.IsZero() || c.Version == "" {
		t.Errorf("没有说明：%+v", c)
	}
}

// 从点到换好：下一次来问收什么时带着编号，机器报回来的记得下，做完了不再叫
func TestUpdateProgram_ThroughTheMachineDoor(t *testing.T) {
	now := time.Unix(carriedBuilt+3600, 0)
	s, err := NewMachineService(t.Context(), openMachineRepo(t), &itemstest.Memory{}, &updatestest.Memory{}, fakeClusters{}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	s.programs = carrying(t, true)
	m, _ := mustAdd(t, s, "c1", "a")
	wanted := func() string {
		plan, err := machine.ParsePlan(s.CollectPlan(m))
		if err != nil || plan.Program != "v2" {
			t.Fatalf("%+v %v", plan, err)
		}
		return plan.Update
	}
	says := func(program string, update machine.UpdateReport) {
		t.Helper()
		report := machine.Report{Revision: m.Collect.revision(), Program: program, Arch: "amd64", Built: time.Unix(carriedBuilt-60, 0), Updater: machine.UpdaterReady, Update: update}
		if err := s.NoteInstalled(t.Context(), m, report.Encode()); err != nil {
			t.Fatal(err)
		}
	}
	says("v1", machine.UpdateReport{})
	if _, err := s.UpdateProgram(t.Context(), m.ID, "alice"); !errors.Is(err, ErrCannotUpdate) || wanted() != "" {
		t.Errorf("没有在送数据也叫它换：%v", err)
	}
	s.registry.seen(m.ID)
	if _, err := s.UpdateProgram(t.Context(), m.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	id := wanted()
	if id == "" {
		t.Fatal("没有告诉它")
	}
	if _, err := s.UpdateProgram(t.Context(), m.ID, "alice"); !errors.Is(err, ErrCannotUpdate) {
		t.Errorf("正在换又点一次：%v", err)
	}
	says("v1", machine.UpdateReport{ID: id, Phase: machine.UpdateReplacing})
	if u, _ := s.LatestUpdate(m); u.Phase != updates.Replacing || u.By != "alice" || wanted() != id {
		t.Errorf("%+v", u)
	}
	says("v2", machine.UpdateReport{ID: id, Phase: machine.UpdateDone})
	if u, _ := s.LatestUpdate(m); u.Phase != updates.Done || wanted() != "" {
		t.Errorf("%+v", u)
	}
	got, _ := s.Get(m.ID)
	if state, _ := s.CompareProgram(got); state != ProgramCurrent {
		t.Errorf("换好了还是 %s", state)
	}
	if _, err := s.UpdateAllPrograms(t.Context(), "c1", "alice"); !errors.Is(err, ErrNothingToUpdate) {
		t.Errorf("都是新的：%v", err)
	}
	if err := s.SetAutoUpdate(t.Context(), "c9", true); !errors.Is(err, ErrNoCluster) {
		t.Errorf("没有这个集群：%v", err)
	}
}
