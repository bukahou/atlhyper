package hosthealth

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

func (w *world) told(t *testing.T) *aiops.MachineTrouble {
	t.Helper()
	all := w.book.HardwareTroubles().All()
	if len(all) > 1 {
		t.Fatalf("一台只有一件：%+v", all)
	}
	if len(all) == 0 {
		return nil
	}
	return &all[0]
}

func (w *world) over(host string) string {
	why, known := w.book.HardwareTroubles().Over(aiops.DetectorHardwareFailing, "c1", host)
	if !known {
		return "unknown"
	}
	return why
}

type registered map[string]bool

func (r registered) IsRegistered(_, machine string) bool { return r[machine] }

// 第一次看见就有几个坏扇区的不提醒，变多了才说；一台上几样一起坏的合成一件，要紧的在前；主控重启之后要等再看见才说得出，时刻不变
func TestTroubles_OnePerMachine(t *testing.T) {
	w := newWorld()
	raid := func(active int) []metrics.SoftArray {
		return []metrics.SoftArray{{Name: "md0", State: "active", Required: 2, Active: active}}
	}
	see := func(after time.Duration, pending int64, active int) {
		w.now = w.now.Add(after)
		w.look(&metrics.HostHealth{Reader: metrics.DiskReaderOK, Disks: []metrics.DiskHealth{w.hdd("sda", pending, 9000)}, Arrays: raid(active)})
	}
	if w.over("node-1") != "unknown" {
		t.Error("还没有看过一遍，说不出")
	}
	see(0, 3, 2)
	if got := w.told(t); got != nil || w.over("node-1") != "" {
		t.Fatalf("第一次看见就这样的不提醒：%+v", got)
	}
	see(time.Hour, 5, 2)
	grew := w.now
	got := w.told(t)
	if got == nil || got.Severity != severity.High || got.Target != "node-1" || got.Kind != aiops.EntityNodeHardware || !got.Since.Equal(grew) || got.Value != 1 {
		t.Fatalf("坏扇区变多：%+v", got)
	}
	if f := got.Hardware.Findings[0]; f.Part != "disk" || f.Name != "sda" || f.Model != "EXAMPLE HDD" || f.Code != "sectors_growing" || *f.Value != 5 || *f.From != 3 {
		t.Errorf("要说得出是哪块盘、从几个到几个：%+v", f)
	}
	see(time.Hour, 5, 1)
	if got = w.told(t); got == nil || got.Value != 2 || got.Hardware.Findings[1].Code != "array_missing" || got.Hardware.Findings[1].Name != "md0" || !got.Since.Equal(grew) {
		t.Fatalf("又少了一块盘，还是这一件：%+v", got)
	}
	w.restart()
	if got = w.told(t); got != nil || w.over("node-1") != "unknown" {
		t.Errorf("刚重启、还没有看见：%+v", got)
	}
	see(time.Minute, 5, 1)
	if got = w.told(t); got == nil || got.Value != 2 || !got.Since.Equal(grew) {
		t.Errorf("重启之后接着说同一件：%+v", got)
	}
	see(8*day, 5, 2)
	if got = w.told(t); got != nil || w.over("node-1") != "" {
		t.Errorf("盘补上了，坏扇区一周没有再多：%+v", got)
	}
}

// 换掉的盘不算好了；读盘的关了满一天不接着说；外面的机器关几天不算没有了，吊销了才是；节点不在集群里满一天才算
func TestTroubles_OverForOtherReasons(t *testing.T) {
	failing := func(w *world) metrics.DiskHealth {
		d := w.ssd("sda", 0.2, 1e12)
		d.State = metrics.HardwarePredictedToFail
		return d
	}
	start := func(outside bool) (*world, registered) {
		w, machines := newWorld(), registered{"node-1": outside}
		w.book.SetMachines(machines)
		w.see(0, w.ssd("sda", 0.2, 1e12))
		w.see(time.Hour, failing(w))
		if got := w.told(t); got == nil || got.Hardware.Findings[0].Code != "failing" {
			t.Fatalf("盘自己说要坏了：%+v", got)
		}
		return w, machines
	}
	w, _ := start(false)
	fresh := w.ssd("sda", 0, 1e9)
	fresh.Model = "EXAMPLE SSD 2"
	w.see(time.Minute, fresh)
	if got := w.told(t); got == nil || w.over("node-1") != "" {
		t.Errorf("不见了一分钟，不算换掉了：%+v", got)
	}
	w.see(goneAfter, fresh)
	if got := w.told(t); got != nil || w.over("node-1") != aiops.ItemOverGone {
		t.Errorf("换掉了：%+v %s", got, w.over("node-1"))
	}

	w, _ = start(false)
	for _, one := range []struct {
		after time.Duration
		over  string
	}{{time.Minute, ""}, {unreadAfter, aiops.ItemOverQuiet}} {
		w.now = w.now.Add(one.after)
		w.look(&metrics.HostHealth{Reader: metrics.DiskReaderSilent})
		if got := w.told(t); (got == nil) != (one.over != "") || w.over("node-1") != one.over {
			t.Errorf("读盘的关了 %s：%+v %q", one.after, got, w.over("node-1"))
		}
	}

	w, _ = start(false)
	w.snap.OTel = &cluster.OTelSnapshot{}
	for after, over := range map[time.Duration]string{time.Hour: "", unreadAfter: aiops.ItemOverGone} {
		at := w.now
		w.now = w.now.Add(after)
		w.book.look(t.Context())
		if got := w.told(t); (got == nil) != (over != "") || w.over("node-1") != over {
			t.Errorf("节点不在集群里 %s：%+v %q", after, got, w.over("node-1"))
		}
		w.now = at
	}

	w, machines := start(true)
	w.snap.OTel = &cluster.OTelSnapshot{}
	w.now = w.now.Add(3 * day)
	if got := w.told(t); got == nil {
		t.Error("外面的机器关了三天，盘还是要坏的")
	}
	machines["node-1"] = false
	if got := w.told(t); got != nil || w.over("node-1") != aiops.ItemOverGone {
		t.Errorf("吊销了：%+v", got)
	}
	w.now = w.now.Add(forgetAfter)
	w.book.look(t.Context())
	if len(w.rows) != 0 {
		t.Errorf("没有了的机器满一周不再记：%d 行", len(w.rows))
	}
}

// 只是有几个坏扇区没有变多的，从来不提醒
func TestTroubles_BadSectorsStayOnThePage(t *testing.T) {
	w := newWorld()
	w.see(0, w.hdd("sda", 0, 100))
	w.see(time.Hour, w.hdd("sda", 4, 101))
	w.see(9*day, w.hdd("sda", 4, 400))
	if got := w.see(time.Hour, w.hdd("sda", 4, 401)).Disks[0]; len(got.Findings) != 1 || got.Findings[0].Code != model.HealthSectorsBad {
		t.Fatalf("页面上还标着：%+v", got.Findings)
	}
	if got := w.told(t); got != nil {
		t.Errorf("没有再变多的不提醒：%+v", got)
	}
}
