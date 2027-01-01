package machines

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// 停下来之后的几分钟里 Station 照样列着它，只是各项一样样查不到了：⛔ 不能拿残缺的盖掉最后一次完整的
func TestLastReading_KeptWhenTheDataRunsOut(t *testing.T) {
	r := newSilenceRig(t, "backup-01")
	enrich := func(reading metrics.NodeMetrics) {
		reading.NodeName = "backup-01"
		r.s.EnrichSnapshot("c1", &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Machines: []metrics.NodeMetrics{reading}}})
	}
	disk := func() float64 {
		m, _ := r.s.Get(r.ids["backup-01"])
		reading := r.s.LastReading(m)
		if reading == nil || reading.GetPrimaryDisk() == nil {
			return -1
		}
		return reading.GetPrimaryDisk().UsagePct
	}
	full := func(used float64) metrics.NodeMetrics {
		return metrics.NodeMetrics{Disks: []metrics.NodeDisk{{MountPoint: "/", TotalBytes: 100, UsagePct: used}}}
	}
	enrich(full(70))
	r.run(30 * time.Second)
	enrich(full(72))
	if got := disk(); got != 72 {
		t.Fatalf("还在送的时候跟着最新的：%v", got)
	}
	r.quiet["backup-01"] = true
	for range 6 {
		r.run(time.Minute)
		if r.now.Second() == 0 {
			enrich(metrics.NodeMetrics{})
		}
	}
	enrich(metrics.NodeMetrics{})
	if got := disk(); got != 72 {
		t.Errorf("停下来之后要留着最后一次的：%v", got)
	}
	// 说「没有声音了」时也说得出磁盘最后是多少
	if list := r.s.SilentMachines(); len(list) != 1 || list[0].DiskPct == nil || *list[0].DiskPct != 72 {
		t.Errorf("通知里的磁盘：%+v", list)
	}
	r.quiet["backup-01"] = false
	r.run(30 * time.Second)
	enrich(full(75))
	if got := disk(); got != 75 {
		t.Errorf("回来之后又跟着最新的：%v", got)
	}
}

// 指标是 Station 送来的，是什么系统只有那台机器上的 Agent 说过：填进快照，也留在最后一次的读数里
func TestEnrichSnapshot_SaysWhichSystem(t *testing.T) {
	r := newSilenceRig(t, "backup-01", "mini")
	m, _ := r.s.Get(r.ids["mini"])
	if err := r.s.NoteInstalled(t.Context(), m, "revision="+m.Collect.revision()+"\nprogram=v1\narch=arm64\nsystem=darwin\n"); err != nil {
		t.Fatal(err)
	}
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Machines: []metrics.NodeMetrics{{NodeName: "backup-01"}, {NodeName: "mini"}}}}
	r.s.EnrichSnapshot("c1", snap)
	if got := snap.OTel.Machines; !got[0].OnLinux() || got[1].Platform != machine.SystemMac {
		t.Errorf("%q、%q", got[0].Platform, got[1].Platform)
	}
}
