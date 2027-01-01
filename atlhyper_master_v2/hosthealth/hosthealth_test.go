package hosthealth

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

type world struct {
	now  time.Time
	snap cluster.ClusterSnapshot
	rows map[string]*database.CapacityResult
	sets int
	book *Book
}

func (w *world) ListAgents() ([]agentmodel.AgentInfo, error) {
	return []agentmodel.AgentInfo{{ClusterID: "c1", Status: agentmodel.StatusOnline}}, nil
}
func (w *world) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return &w.snap, nil }
func (w *world) Upsert(_ context.Context, r *database.CapacityResult) error {
	w.sets++
	w.rows[r.Key] = r
	return nil
}
func (w *world) List(context.Context, string, string) (out []*database.CapacityResult, _ error) {
	for _, r := range w.rows {
		out = append(out, r)
	}
	return out, nil
}
func (w *world) Get(context.Context, string, string, string) (*database.CapacityResult, error) {
	return nil, nil
}
func (w *world) Delete(_ context.Context, _, _, key string) error { delete(w.rows, key); return nil }

func newWorld() *world {
	w := &world{now: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC), rows: map[string]*database.CapacityResult{}}
	w.restart()
	return w
}

func (w *world) restart() {
	w.book = NewBook(w, w)
	w.book.now = func() time.Time { return w.now }
}

// see 过了 after 之后送来这几块盘，看一遍，回页面上的样子
func (w *world) see(after time.Duration, disks ...metrics.DiskHealth) model.HostHealth {
	w.now = w.now.Add(after)
	return w.look(&metrics.HostHealth{Reader: metrics.DiskReaderOK, Disks: disks})
}

func (w *world) look(h *metrics.HostHealth) model.HostHealth {
	w.snap.OTel = &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{{NodeName: "node-1", Timestamp: w.now, Health: h}}}
	w.book.look(context.Background())
	return w.book.View("c1", &w.snap.OTel.MetricsNodes[0], nil, false)
}

func (w *world) ssd(device string, used, written float64) metrics.DiskHealth {
	at := w.now
	return metrics.DiskHealth{Device: device, Model: "EXAMPLE SSD", Kind: "ssd", SizeBytes: 5e11, ReadAt: &at, State: metrics.HardwareOK, EnduranceUsed: &used, WrittenBytes: &written}
}

func (w *world) hdd(device string, pending, hours int64) metrics.DiskHealth {
	at := w.now
	return metrics.DiskHealth{Device: device, Model: "EXAMPLE HDD", Kind: "hdd", SizeBytes: 4e12, ReadAt: &at, State: metrics.HardwareOK, Pending: &pending, PowerOnHours: &hours}
}

func codes(found []model.HealthFinding) (out string) {
	for _, f := range found {
		if out += " " + string(f.Code); f.Known {
			out += "*"
		}
	}
	return out
}

// 不够久、没有变过都说不准；变过一格只说至少；变过两格才估。主控重启之后接着算
func TestWear_NeedsStepsBeforeItSaysANumber(t *testing.T) {
	w := newWorld()
	step := func(after time.Duration, used float64) model.DiskWear {
		w.now = w.now.Add(after)
		return w.see(0, w.ssd("sda", used, 1e12)).Disks[0].Wear
	}
	if got := step(0, 0.5); got.State != model.WearTooEarly || got.Days != nil || *got.UsedPct != 50 {
		t.Fatalf("刚看见：%+v", got)
	}
	if got := step(5*day, 0.51); got.State != model.WearTooEarly {
		t.Errorf("才五天：%+v", got)
	}
	if got := step(5*day, 0.51); got.State != model.WearAtLeast || *got.Days != 245 {
		t.Errorf("十天里变了一格，下一格随时会变：一天最多 0.2 格，至少还有 245 天：%+v", got)
	}
	w.restart()
	if got := step(5*day, 0.52); got.State != model.WearEstimated || *got.Days != 480 {
		t.Errorf("十天变一格，还剩 48 格：%+v", got)
	}
	if got := step(90*day, 0.52); got.State != model.WearEstimated || *got.Days < 2000 {
		t.Errorf("之后三个月没有再变，不能还按原来的快慢：%+v", got)
	}
	if got := step(day, 1.02); got.State != model.WearPast || *got.UsedPct != 102 {
		t.Errorf("过了厂家说的：%+v", got)
	}
}

// 变过两格之前先给一个估的：用掉一半时写了 100 TB，还能写 100 TB，每天写 100 GB ⇒ 1000 天。用得很少的不估，估的不拿来判好坏
func TestWear_RoughBeforeItMoves(t *testing.T) {
	for name, one := range map[string]struct {
		used, written, perDay float64
		state                 model.DiskWearState
		days                  float64
	}{
		"用掉一半":     {0.5, 100e12, 100e9, model.WearRough, 1001},
		"用得很少":     {0.04, 8e12, 100e9, model.WearBarelyUsed, 0},
		"最近没有写过":   {0.5, 100e12, 0, model.WearTooEarly, 0},
		"到线上了就开始估": {0.05, 5e12, 50e9, model.WearRough, 1919},
	} {
		w := newWorld()
		if got := w.see(0, w.ssd("sda", one.used, one.written)).Disks[0].Wear; got.Days != nil {
			t.Errorf("%s：才看见，不给数：%+v", name, got)
		}
		w.now = w.now.Add(day)
		got := w.see(0, w.ssd("sda", one.used, one.written+one.perDay)).Disks[0]
		if got.Wear.State != one.state || (got.Wear.Days == nil) != (one.days == 0) || got.Wear.Days != nil && (*got.Wear.Days < one.days-1 || *got.Wear.Days > one.days+1) {
			t.Errorf("%s：%+v %v", name, got.Wear, got.Wear.Days)
		}
		if got.Tone != model.ToneOK {
			t.Errorf("%s：%s", name, got.Tone)
		}
	}
}

// 在睡的盘照送旧数：不当成新读的，不算看了多久，也不说最近一天写了多少
func TestAsleep_OldNumbersAreNotNew(t *testing.T) {
	w := newWorld()
	w.see(0, w.ssd("sda", 0.5, 1e12))
	w.now = w.now.Add(25 * time.Hour)
	awake := w.ssd("sda", 0.5, 1.025e12)
	if got := w.see(0, awake).Disks[0]; got.WrittenDayBytes == nil || *got.WrittenDayBytes != 24e9 || got.Reused {
		t.Fatalf("25 小时写了 25 GB：%+v", got.WrittenDayBytes)
	}
	sets := w.sets
	for range 60 {
		w.see(12*time.Hour, awake)
	}
	got := w.see(0, awake).Disks[0]
	if got.Wear.WatchedDays != 1 || got.WrittenDayBytes != nil || !got.Reused || !got.ReadAt.Equal(time.Date(2030, 1, 2, 1, 0, 0, 0, time.UTC)) {
		t.Errorf("一个月没有再读过：%+v", got)
	}
	if w.sets != sets {
		t.Errorf("没有新的也写库：%d 次", w.sets-sets)
	}
}

// 第一次看见就有的只标在页面上；变多了才算，满七天没有再多就不再说在变多
func TestSectors_OnlyGrowingCounts(t *testing.T) {
	w := newWorld()
	see := func(after time.Duration, pending int64) (string, model.HostHealth) {
		w.now = w.now.Add(after)
		h := w.see(0, w.hdd("sda", pending, 100))
		return codes(h.Disks[0].Findings), h
	}
	if got, h := see(0, 3); got != " sectors_bad*" || h.Worst != nil || h.Tone != model.ToneOK {
		t.Fatalf("买来就有几个：%s %+v", got, h.Worst)
	}
	if got, h := see(time.Hour, 5); got != " sectors_growing" || h.Worst == nil || *h.Worst.Finding.From != 3 || *h.Worst.Finding.Value != 5 || h.Tone != model.ToneCrit {
		t.Fatalf("变多了：%s %+v", got, h.Worst)
	}
	w.restart()
	if got, _ := see(6*day, 5); got != " sectors_growing" {
		t.Errorf("还不到七天：%s", got)
	}
	if got, _ := see(day, 5); got != " sectors_bad*" {
		t.Errorf("七天没有再多：%s", got)
	}
	if got, _ := see(time.Hour, 0); got != "" {
		t.Errorf("写过一遍又读得出了：%s", got)
	}
	if got, _ := see(time.Hour, 1); got != " sectors_growing" {
		t.Errorf("从 0 又变多：%s", got)
	}
}

// 重启之后名字对调：记录跟着盘走，不说另一块的坏扇区变多了
func TestDisks_SwappedNames(t *testing.T) {
	w := newWorld()
	w.see(0, w.hdd("sda", 0, 1000), w.hdd("sdb", 7, 5000))
	w.now = w.now.Add(2 * time.Hour)
	for _, d := range w.see(0, w.hdd("sda", 7, 5002), w.hdd("sdb", 0, 1002)).Disks {
		if want := map[string]string{"sda": " sectors_bad*", "sdb": ""}[d.Device]; codes(d.Findings) != want {
			t.Errorf("%s：%s", d.Device, codes(d.Findings))
		}
	}
	if len(w.rows) != 2 {
		t.Errorf("还是两块盘：%d 笔", len(w.rows))
	}
	w.now = w.now.Add(time.Hour)
	if got := w.see(0, w.hdd("sda", 9, 5003), w.hdd("sdb", 9, 3)); codes(got.Disks[0].Findings) != " sectors_growing" || codes(got.Disks[1].Findings) != " sectors_bad*" {
		t.Errorf("sda 是在变多，sdb 换了一块新来的：%+v", got.Disks)
	}
}

// 盘自己说的、软 RAID、ZFS：第一次看见就这样的标着、不当成新的，后来才这样的才是
func TestStates_KnownFromTheStart(t *testing.T) {
	w := newWorld()
	array := func(active int) model.HostHealth {
		w.now = w.now.Add(time.Minute)
		return w.look(&metrics.HostHealth{Reader: metrics.DiskReaderNotInstalled, Arrays: []metrics.SoftArray{{Name: "md0", State: metrics.ArrayActive, Active: active, Required: 4}},
			Pools: []metrics.StoragePool{{Name: "tank", State: metrics.PoolOnline}}})
	}
	if h := array(3); codes(h.Arrays[0].Findings) != " array_missing*" || h.Worst == nil || h.Worst.Part != model.HealthPartArray || h.Reader.Fix != model.HealthFixCheckReader {
		t.Fatalf("装上时就少一块：%+v", h)
	}
	if h := array(2); codes(h.Arrays[0].Findings) != " array_missing" {
		t.Errorf("又少了一块：%s", codes(h.Arrays[0].Findings))
	}
	if h := array(4); h.Tone != model.ToneOK || h.Worst != nil {
		t.Errorf("换好了：%+v", h)
	}
	if h := array(3); codes(h.Arrays[0].Findings) != " array_missing" {
		t.Errorf("再坏是新的：%s", codes(h.Arrays[0].Findings))
	}
}

// 开机以来的次数：第一次看见时已有的不算，重启归零不当成变少，一天里满十次才说
func TestMemory_CountsWhatIsNew(t *testing.T) {
	w := newWorld()
	see := func(after time.Duration, corrected int64) string {
		w.now = w.now.Add(after)
		return codes(w.look(&metrics.HostHealth{Reader: metrics.DiskReaderSilent, Memory: &metrics.MemoryErrors{Corrected: corrected}}).Memory.Findings)
	}
	for _, one := range []struct {
		after     time.Duration
		corrected int64
		want      string
	}{{0, 500, ""}, {time.Hour, 509, ""}, {time.Hour, 510, " memory_corrected"}, {time.Hour, 0, " memory_corrected"}, {23 * time.Hour, 0, ""}, {time.Hour, 9, ""}, {time.Hour, 2, " memory_corrected"}} {
		if got := see(one.after, one.corrected); got != one.want {
			t.Errorf("%d 次：%q，应为 %q", one.corrected, got, one.want)
		}
	}
}

// 各种读不到分得开，写得出怎么才有；只有读不到的盘时不说好
func TestReader_SaysHowToGetIt(t *testing.T) {
	of := func(h *metrics.HostHealth, platform string, outside bool) model.HostHealth {
		return (*Book)(nil).View("c1", &metrics.NodeMetrics{NodeName: "backup-01", Health: h, Platform: platform}, []model.NodeVolume{{Mount: "/", Device: "/dev/sda2"}, {Mount: "/data", Device: "/dev/sdb1"}}, outside)
	}
	for _, one := range []struct {
		reader        string
		node, machine model.HealthFix
	}{
		{metrics.DiskReaderSilent, model.HealthFixEnableChart, model.HealthFixRerunInstall}, {metrics.DiskReaderNotInstalled, model.HealthFixCheckReader, model.HealthFixRerunInstall},
		{metrics.DiskReaderStopped, model.HealthFixCheckReader, model.HealthFixCheckTimer}, {metrics.DiskReaderOK, "", ""}, {metrics.DiskReaderNotSeen, "", ""},
	} {
		h := &metrics.HostHealth{Reader: one.reader}
		if node, machine := of(h, "", false).Reader, of(h, "", true).Reader; string(node.State) != one.reader || node.Fix != one.node || machine.Fix != one.machine {
			t.Errorf("%s：%+v %+v", one.reader, node, machine)
		}
	}
	if got := of(nil, "", false).Reader; got.State != model.HealthReaderOldStation {
		t.Errorf("旧的 Station：%+v", got)
	}
	if got := of(nil, "darwin", true).Reader; got.State != model.HealthReaderNotLinux {
		t.Errorf("Mac：%+v", got)
	}
	got := of(&metrics.HostHealth{Reader: metrics.DiskReaderOK, Disks: []metrics.DiskHealth{{Device: "sda", Unread: "unsupported"}}}, "", false)
	if d := got.Disks[0]; got.Tone != model.ToneUnknown || d.Tone != model.ToneUnknown || d.Unread != "unsupported" || d.Pending != nil || d.Wear.State != model.WearNotGiven || len(d.Mounts) != 1 || d.Mounts[0] != "/" {
		t.Errorf("虚拟机的盘：%+v", got)
	}
}
