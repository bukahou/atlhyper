package scripts

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/machines/items"
	"AtlHyper/atlhyper_master_v2/machines/items/itemstest"
	"AtlHyper/model_v3/machine"
)

// bench 一台机器：时间由测试拨
type bench struct {
	t    *testing.T
	repo *itemstest.Memory
	book *Book
	now  time.Time
	off  []Span
	boot time.Time
}

func (b *bench) OffSpans(context.Context, string) ([]Span, time.Time) { return b.off, b.boot }

func newBench(t *testing.T) *bench {
	b := &bench{t: t, repo: &itemstest.Memory{}, now: begin.Add(day + 12*time.Hour)}
	b.restart()
	return b
}

func (b *bench) restart() {
	b.t.Helper()
	if b.book != nil {
		b.book.Save(b.t.Context())
	}
	b.book = NewBook(b.repo, b, func() time.Time { return b.now })
	if err := b.book.Load(b.t.Context()); err != nil {
		b.t.Fatal(err)
	}
}

const host = "m1"

// see 过了 after 之后又抓到一次：list 是那时的几个脚本
func (b *bench) see(after time.Duration, list ...machine.Script) {
	b.now = b.now.Add(after)
	for i := range list {
		if list[i].At.IsZero() {
			list[i].At = b.now.Add(-20 * time.Second)
		}
	}
	b.book.Note(b.t.Context(), host, list)
}

func (b *bench) states(since time.Time) string {
	now := b.book.Now(b.t.Context(), host, since)
	var out []string
	for _, f := range now.Failed {
		out = append(out, "失败 "+f.Script)
	}
	for _, l := range now.Late {
		out = append(out, "没跑 "+l.Script)
	}
	return strings.Join(out, "，")
}

func timer(name string, start time.Time, result machine.RunResult) machine.Script {
	return machine.Script{Kind: machine.ScriptTimer, Name: name, Runs: []machine.ScriptRun{{Start: start, Result: result}}}
}

func cron(name string, start time.Time, code int, took int64) machine.Script {
	run := machine.ScriptRun{Start: start, Result: machine.RunOK, Seconds: &took, ExitCode: &code}
	if code != 0 {
		run.Result = machine.RunFailed
	}
	return machine.Script{Kind: machine.ScriptCron, Name: name, User: "root", Runs: []machine.ScriptRun{run}}
}

// 失败了：跑完失败才说，连着失败是同一件，成功了就没有了；说得出退出码、平时用多久、几次里失败几次
func TestFailed(t *testing.T) {
	b := newBench(t)
	since, start := b.now, b.now
	for i := range 5 {
		b.see(time.Hour, cron("backup", start.Add(time.Duration(i)*time.Hour), 0, int64(700+i)))
	}
	first := start.Add(5 * time.Hour)
	running := cron("backup", first, 0, 0)
	running.Runs = []machine.ScriptRun{{Start: first, Result: machine.RunRunning}}
	if b.see(30*time.Minute, running); b.states(since) != "" {
		t.Errorf("还在跑：%s", b.states(since))
	}
	b.see(time.Minute, cron("backup", first, 1, 4))
	b.see(time.Hour, cron("backup", first.Add(time.Hour), 3, 5))
	now := b.book.Now(t.Context(), host, since)
	if len(now.Failed) != 1 || len(now.Late) != 0 {
		t.Fatalf("%+v", now)
	}
	f := now.Failed[0]
	if f.Script != "backup" || !f.Since.Equal(first) || !f.LastAt.Equal(first.Add(time.Hour)) || *f.ExitCode != 3 || *f.Seconds != 5 || *f.UsualSeconds != 702 || f.Failures != 2 || f.Runs != 7 {
		t.Errorf("%+v", f)
	}
	b.restart()
	if b.see(time.Minute, cron("backup", first.Add(time.Hour), 3, 5)); b.states(since) != "失败 backup" {
		t.Errorf("重启之后：%q", b.states(since))
	}
	if b.see(time.Hour, cron("backup", first.Add(2*time.Hour), 0, 700)); b.states(since) != "" {
		t.Errorf("成功之后：%q", b.states(since))
	}
	if over, known := b.book.Now(t.Context(), host, since).Over("backup"); over != "" || !known {
		t.Errorf("为什么没有了：%q %v", over, known)
	}
}

// 这几种都不说失败：接进来之前就失败着的、有人让它不提醒的、定时器停了的、机器上没有了的
func TestFailed_NotTold(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(b *bench, ref items.Ref)
		over   string
		known  bool
	}{
		"有人让它不提醒": {func(b *bench, ref items.Ref) {
			if err := b.book.SetQuiet(b.t.Context(), ref, true); err != nil {
				b.t.Fatal(err)
			}
		}, aiops.ScriptOverQuiet, true},
		"定时器停了": {func(b *bench, _ items.Ref) {
			s := timer("report", b.now.Add(-time.Hour), machine.RunFailed)
			s.Paused = true
			b.see(time.Minute, s)
		}, aiops.ScriptOverGone, true},
		"机器上没有了": {func(b *bench, _ items.Ref) {
			for range 7 {
				b.see(time.Minute, timer("other", b.now.Add(-time.Hour), machine.RunOK))
			}
		}, aiops.ScriptOverGone, true},
		"数据断了": {func(b *bench, _ items.Ref) { b.now = b.now.Add(10 * time.Minute) }, "", false},
	} {
		b := newBench(t)
		since, start := b.now, b.now.Add(time.Minute)
		b.see(2*time.Minute, timer("report", start, machine.RunFailed), timer("other", start, machine.RunOK))
		if got := b.states(since); got != "失败 report.timer" {
			t.Fatalf("%s 之前：%q", name, got)
		}
		tc.change(b, items.Ref{MachineID: host, Kind: "timer", Name: "report"})
		now := b.book.Now(t.Context(), host, since)
		if len(now.Failed) != 0 {
			t.Errorf("%s：还在说", name)
		}
		if over, known := now.Over("report.timer"); over != tc.over || known != tc.known {
			t.Errorf("%s：为什么没有了 %q %v", name, over, known)
		}
	}
	b := newBench(t)
	b.see(time.Minute, timer("report", b.now.Add(-day), machine.RunFailed))
	if got := b.states(b.now.Add(-time.Hour)); got != "" {
		t.Errorf("接进来之前就失败着的：%q", got)
	}
}

// 没按时跑：照时刻表看着，停了就说，又跑了就没有了；系统自带的、停着的不说
func TestLate(t *testing.T) {
	b := newBench(t)
	since, start := b.now, b.now
	quick := func(name string, i int) machine.Script {
		return timer(name, start.Add(time.Duration(i)*5*time.Minute), machine.RunOK)
	}
	for i := range 4 {
		stopped := quick("stopped", i)
		stopped.Paused = i == 3
		b.see(5*time.Minute, quick("sync", i), quick("apt-daily", i), stopped)
	}
	last := func() []machine.Script {
		stopped := quick("stopped", 3)
		stopped.Paused = true
		return []machine.Script{quick("sync", 3), quick("apt-daily", 3), stopped}
	}
	for range 9 { // 该在 5 分钟后跑，再等 10 分钟
		if b.see(time.Minute, last()...); b.states(since) != "" {
			t.Fatalf("%s 就说了：%s", b.now.Sub(start), b.states(since))
		}
	}
	b.see(2*time.Minute, last()...)
	if got := b.states(since); got != "没跑 sync.timer" {
		t.Fatalf("%s：%q", b.now.Sub(start), got)
	}
	if l := b.book.Now(t.Context(), host, since).Late[0]; l.EverySeconds != 300 || !l.LastAt.Equal(start.Add(15*time.Minute)) || !l.Since.Equal(start.Add(20*time.Minute)) {
		t.Errorf("%+v", l)
	}
	b.now = b.now.Add(10 * time.Minute) // 数据断了：不再说它现在晚了，也说不出好了没有
	if now := b.book.Now(t.Context(), host, since); len(now.Late) != 0 {
		t.Error("没有数据了还在说")
	} else if _, known := now.Over("sync.timer"); known {
		t.Error("没有数据了却说得出好了")
	}
	b.see(time.Minute, quick("sync", 9), quick("apt-daily", 3))
	if got := b.states(since); got != "" {
		t.Errorf("又跑了：%q", got)
	}
}

// 隔一阵带来的早先几次并得进来，与已经知道的同一次不重；同一份再来一遍什么也不变
func TestNote_EarlierRuns(t *testing.T) {
	b := newBench(t)
	at := b.now
	one := timer("sync", at.Add(-10*time.Minute), machine.RunFailed)
	one.At = at
	b.see(0, one)
	with := one
	with.Runs = []machine.ScriptRun{{Start: at.Add(-30 * time.Minute), Result: machine.RunUnknown}, {Start: at.Add(-20 * time.Minute), Result: machine.RunUnknown}, one.Runs[0]}
	b.see(10*time.Second, with)
	with.Runs[2].Result = machine.RunUnknown // 早先那一段里不知道结果
	b.see(10*time.Second, with)
	got := b.book.Of(t.Context(), host)
	if len(got) != 1 || len(got[0].State.Runs) != 3 || got[0].State.Runs[2].Result != machine.RunFailed || !got[0].State.First.Equal(at.Add(-30*time.Minute)) {
		t.Errorf("%+v", got)
	}
}

// 太久没看到的从记录里拿掉
func TestSave_ForgetsGone(t *testing.T) {
	b := newBench(t)
	b.see(0, timer("old", b.now, machine.RunOK), timer("kept", b.now, machine.RunOK))
	for range 16 {
		b.see(day, timer("kept", b.now, machine.RunOK))
		b.book.Save(t.Context())
	}
	names := []string{}
	for _, s := range b.book.Of(t.Context(), host) {
		names = append(names, s.Name)
	}
	if !slices.Equal(names, []string{"kept"}) {
		t.Errorf("还留着 %q", names)
	}
}

func TestIsBuiltin(t *testing.T) {
	for name, want := range map[string]bool{
		"apt-daily": true, "systemd-tmpfiles-clean": true, "logrotate": true, "fwupd-refresh": true, "snapd.snap-repair": true, "dnf-makecache": true,
		"backup": false, "apt-daily-report": false, "logrotate-app": false, "certbot": false, "nightly-report": false, "": false,
	} {
		if IsBuiltin(name) != want {
			t.Errorf("%q 算系统自带的 = %v", name, !want)
		}
	}
}
