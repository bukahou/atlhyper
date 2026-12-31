package updates

import (
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/machines/updates/updatestest"
	"AtlHyper/model_v3/machine"
)

var errDisk = errors.New("写不了")

// yard 一个集群 c1 里的几台机器：上面各是哪一版，主控带着哪一版
type yard struct {
	*Book
	t       *testing.T
	repo    *updatestest.Memory
	carried string
	on      map[string]string // 机器 → 装着的版本；都比带着的旧，除非一样
	silent  map[string]bool
	other   map[string]string // 另一种系统的机器 → 主控带着给它的是哪一版
	at      time.Time
}

func (y *yard) Clusters() []string { return []string{"c1"} }
func (y *yard) ClusterOf(id string) (string, bool) {
	_, ok := y.on[id]
	return "c1", ok
}
func (y *yard) Updatable(string) []Target {
	var out []Target
	for id, version := range y.on {
		carried := y.carried
		if own, ok := y.other[id]; ok {
			carried = own
		}
		if version != carried && !y.silent[id] {
			out = append(out, Target{MachineID: id, Name: id, Version: carried, From: version})
		}
	}
	slices.SortFunc(out, func(a, b Target) int { return int(a.Name[0]) - int(b.Name[0]) })
	return out
}

func newYard(t *testing.T) *yard {
	y := &yard{t: t, repo: &updatestest.Memory{}, carried: "v2", on: map[string]string{"a": "v1", "b": "v1", "c": "v1"}, silent: map[string]bool{}, at: time.Unix(1767088800, 0)}
	y.restart()
	return y
}

// restart 主控重启：只剩库里的
func (y *yard) restart() {
	y.Book = NewBook(y.repo, y, func() time.Time { return y.at })
	if err := y.Load(y.t.Context()); err != nil {
		y.t.Fatal(err)
	}
}

func (y *yard) request(ids ...string) int {
	y.t.Helper()
	n, err := y.Request(y.t.Context(), "c1", ids, "alice")
	if err != nil {
		y.t.Fatal(err)
	}
	return n
}

// says 机器说到哪一步了
func (y *yard) says(id string, phase machine.UpdatePhase, reason machine.UpdateReason) {
	y.t.Helper()
	if phase == machine.UpdateDone {
		y.on[id] = y.carried
	}
	if err := y.Report(y.t.Context(), id, machine.UpdateReport{ID: y.latest[id].ID, Phase: phase, Reason: reason}); err != nil {
		y.t.Fatal(err)
	}
}

func (y *yard) phases(want map[string]Phase) {
	y.t.Helper()
	for id := range y.on {
		if got, _ := y.Latest(id); got.Phase != want[id] {
			y.t.Errorf("%s 是 %q，要 %q", id, got.Phase, want[id])
		}
	}
}

// 点全部：一台成了才叫下一台；主控中间重启也接得上
func TestBook_OneAfterAnother(t *testing.T) {
	y := newYard(t)
	if n := y.request(); n != 3 {
		t.Fatalf("排上了 %d 台", n)
	}
	y.phases(map[string]Phase{"a": Asked, "b": Queued, "c": Queued})
	if y.Wanted("a") == "" || y.Wanted("b") != "" {
		t.Error("只叫 a")
	}
	y.says("a", machine.UpdateDownloading, "")
	y.says("a", machine.UpdateReplacing, "")
	y.restart()
	y.Step(t.Context())
	y.phases(map[string]Phase{"a": Replacing, "b": Queued, "c": Queued})
	if y.request() != 0 {
		t.Error("在排、在换的又排了一次")
	}
	y.says("a", machine.UpdateDone, "")
	y.phases(map[string]Phase{"a": Done, "b": Asked, "c": Queued})
	if y.Wanted("a") != "" {
		t.Error("换好了还叫它换")
	}
	y.says("b", machine.UpdateDone, "")
	y.says("c", machine.UpdateDone, "")
	y.phases(map[string]Phase{"a": Done, "b": Done, "c": Done})
	if u, _ := y.Latest("c"); u.Version != "v2" || u.From != "v1" || u.By != "alice" {
		t.Errorf("记下的 %+v", u)
	}
}

// 有一台没有换成，后面的不换了；说得出是哪台、为什么。只点一台的也一样
func TestBook_StopsAtTheFirstFailure(t *testing.T) {
	y := newYard(t)
	y.request()
	y.says("a", machine.UpdateFailed, machine.ReasonExited)
	y.phases(map[string]Phase{"a": Failed})
	y.Step(t.Context())
	y.phases(map[string]Phase{"a": Failed})
	if got := y.StoppedAt("c1", "v2"); !slices.Equal(got, []string{"a"}) || y.StoppedAt("c1", "v3") != nil {
		t.Errorf("停在 %v", got)
	}
	if u, _ := y.Latest("a"); u.Reason != machine.ReasonExited {
		t.Errorf("为什么：%q", u.Reason)
	}
	if y.request("b") != 1 { // 人看过了，点别的一台照样换
		t.Error("点不了别的")
	}
	y.phases(map[string]Phase{"a": Failed, "b": Asked})
}

// 等不到那台机器说怎样了，也算没有换成；它后来说的照样记下
func TestBook_NoAnswer(t *testing.T) {
	for phase, step := range map[Phase]machine.UpdatePhase{Asked: "", Downloading: machine.UpdateDownloading, Replacing: machine.UpdateReplacing} {
		y := newYard(t)
		y.request("a")
		if step != "" {
			y.says("a", step, "")
		}
		y.at = y.at.Add(waitAtMost[phase])
		y.Step(t.Context())
		y.phases(map[string]Phase{"a": phase})
		y.at = y.at.Add(time.Second)
		y.Step(t.Context())
		if u, _ := y.Latest("a"); u.Phase != Failed || u.Reason != machine.ReasonNoAnswer || y.Wanted("a") != "" {
			t.Errorf("%s 等了很久：%+v", phase, u)
		}
		y.says("a", machine.UpdateDone, "")
		y.phases(map[string]Phase{"a": Done})
		y.says("a", machine.UpdateFailed, machine.ReasonExited)
		y.phases(map[string]Phase{"a": Done})
	}
}

// 轮到时已经没有声音、已经换过的，不等它；排着的时候主控又换了一版，换成现在的那一版
func TestBook_WhenItsTurnComes(t *testing.T) {
	y := newYard(t)
	y.request()
	y.silent["b"], y.carried = true, "v3"
	y.says("a", machine.UpdateDone, "")
	y.phases(map[string]Phase{"a": Done, "c": Asked})
	if u, _ := y.Latest("c"); u.Version != "v3" {
		t.Errorf("换成 %s", u.Version)
	}
}

// 不是这一次的不理：以前的编号、没有要过的
func TestBook_IgnoresOtherUpdates(t *testing.T) {
	y := newYard(t)
	y.request("a")
	for _, id := range []string{"a", "b", "没有这台"} {
		if err := y.Report(t.Context(), id, machine.UpdateReport{ID: "0123", Phase: machine.UpdateDone}); err != nil {
			t.Fatal(err)
		}
	}
	y.phases(map[string]Phase{"a": Asked})
}

// 自动更新：开着的，有新的一版就一台一台换；没有换成的停在那一版，下一版再来，或人点成了再接着
func TestBook_Auto(t *testing.T) {
	y := newYard(t)
	y.Step(t.Context())
	y.phases(nil)
	if err := y.SetAuto(t.Context(), "c1", true); err != nil {
		t.Fatal(err)
	}
	y.restart()
	y.Step(t.Context())
	y.phases(map[string]Phase{"a": Asked, "b": Queued, "c": Queued})
	if u, _ := y.Latest("a"); u.By != "" {
		t.Errorf("自动的写成 %q 点的", u.By)
	}
	y.says("a", machine.UpdateDone, "")
	y.says("b", machine.UpdateFailed, machine.ReasonNotReaching)
	y.Step(t.Context())
	y.phases(map[string]Phase{"a": Done, "b": Failed})
	y.request("b")
	y.says("b", machine.UpdateDone, "")
	y.Step(t.Context())
	y.phases(map[string]Phase{"a": Done, "b": Done, "c": Asked})
	y.says("c", machine.UpdateFailed, machine.ReasonExited)
	y.carried = "v3"
	y.Step(t.Context())
	y.phases(map[string]Phase{"a": Asked, "b": Queued, "c": Queued})
	if err := y.SetAuto(t.Context(), "c1", false); err != nil || y.Auto("c1") {
		t.Error("关不掉", err)
	}
	y.says("a", machine.UpdateFailed, machine.ReasonExited)
	y.carried = "v4"
	y.Step(t.Context())
	y.phases(map[string]Phase{"a": Failed})
}

// 库写不了时内存里也不改：不然重启一次就两样
func TestBook_WritesFirst(t *testing.T) {
	y := newYard(t)
	y.repo.Fail = errDisk
	if _, err := y.Request(t.Context(), "c1", nil, "alice"); !errors.Is(err, errDisk) {
		t.Errorf("没有说写不了：%v", err)
	}
	y.phases(nil)
}

func TestBook_ForgetsRevoked(t *testing.T) {
	y := newYard(t)
	y.request()
	delete(y.on, "a")
	y.ForgetMachine("a")
	y.Step(t.Context())
	y.phases(map[string]Phase{"b": Asked, "c": Queued})
}

// 给各种系统的程序各有各的版本：一种的没有换成，停的只是它那一版，别的系统的照样自动换
func TestBook_AutoStopsPerVersion(t *testing.T) {
	y := newYard(t)
	y.on = map[string]string{"a": "v1", "b": "v1", "m": "mac-1", "n": "mac-1"}
	y.other = map[string]string{"m": "mac-2", "n": "mac-2"}
	if err := y.SetAuto(t.Context(), "c1", true); err != nil {
		t.Fatal(err)
	}
	y.Step(t.Context())
	y.says("a", machine.UpdateFailed, machine.ReasonExited)
	y.Step(t.Context())
	y.phases(map[string]Phase{"a": Failed, "m": Asked, "n": Queued})
	y.says("m", machine.UpdateDone, "")
	y.on["m"] = "mac-2"
	y.says("n", machine.UpdateFailed, machine.ReasonExited)
	y.Step(t.Context())
	y.phases(map[string]Phase{"a": Failed, "m": Done, "n": Failed})
	if got := y.StoppedAt("c1", "v2", "mac-2"); !slices.Equal(got, []string{"a", "n"}) {
		t.Errorf("停着的是 %q", got)
	}
	if got := y.StoppedAt("c1", "v2"); !slices.Equal(got, []string{"a"}) {
		t.Errorf("停在 v2 的是 %q", got)
	}
}
