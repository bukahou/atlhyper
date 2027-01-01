package platformhealth

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

func stalledLab(t *testing.T) *lab {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.step(4)
	l.disks["node-2/sda"] = 3000
	l.expect(l.step(3), fault(node("node-2"), aiops.PlatformWriteStalled, critical))
	return l
}

// 卡得更死：每分钟只写得成几次、每次 20 秒。还是出事，而且算新证据
func TestDisk_GetsWorse(t *testing.T) {
	l := stalledLab(t)
	l.disks["node-2/sda"], l.writes["node-2/sda"] = 20000, 0.1
	for i := range 30 {
		got := l.step(1)
		l.expect(got, fault(node("node-2"), aiops.PlatformWriteStalled, critical))
		if got[0].Held {
			t.Fatalf("第 %d 轮不算新证据", i+1)
		}
	}
	if r := l.expectRow(diskRow, model.ToneCrit, model.PlatformDiskSlow); r.Text.Params["ms"] != 20000.0 {
		t.Errorf("%+v", r)
	}
	l.disks["node-2/sda"], l.writes["node-2/sda"] = 0.4, 20
	l.expect(l.step(1))
}

// 出事之后那台的指标断了、或一次都写不成（算不出耗时）：先留着上一次的，写不当成好了；太久还没有就放手
func TestDisk_LosesReadings(t *testing.T) {
	for name, lose := range map[string]func(l *lab){
		"指标断了":   func(l *lab) { l.noMetrics["node-2"] = true },
		"一次都写不成": func(l *lab) { l.disks["node-2/sda"], l.writes["node-2/sda"] = 0, 0 },
	} {
		l := stalledLab(t)
		lose(l)
		l.expect(l.step(7), fault(node("node-2"), aiops.PlatformWriteStalled, critical))
		if r := l.expectRow(diskRow, model.ToneUnknown, model.PlatformDiskLost); r.Text.Params["node"] != "node-2" || r.Text.Params["device"] != "sda" || r.Subject != node("node-2") {
			t.Errorf("%s：%+v", name, r)
		}
		got := l.step(8)
		l.expect(got, fault(node("node-2"), aiops.PlatformWriteStalled, critical))
		if !got[0].Held {
			t.Errorf("%s：没标成接着用上一次的", name)
		}
		l.expect(l.step(14))
	}
}

// 机械盘从「几乎卡住」回到平时的几百毫秒就是好了：之后不写了，不说成「刚才很慢、现在没有读数」
func TestDisk_SlowDiskBackToUsual(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.disks["node-2/sda"] = 1500
	l.step(4)
	l.disks["node-2/sda"] = 400
	l.expect(l.step(2))
	l.disks["node-2/sda"], l.writes["node-2/sda"] = 0, 0
	l.expect(l.step(8))
	l.expectRow(diskRow, model.ToneOK, model.PlatformDiskOK)
}

// 读数断过又回来：还慢就接着算同一处，不先放掉；好了马上没有
func TestDisk_ReadingsComeBack(t *testing.T) {
	l := stalledLab(t)
	l.noMetrics["node-2"] = true
	l.step(8)
	l.noMetrics = map[string]bool{}
	for range 4 {
		l.expect(l.step(1), fault(node("node-2"), aiops.PlatformWriteStalled, critical))
	}
	l.disks["node-2/sda"] = 0.4
	l.expect(l.step(1))
}

// 平时快、写得勤的盘一下子只写得成几次、每次好几秒：算；很久没写、停转过的盘醒来那一次慢：不算
func TestDisk_FewWrites(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.step(5)
	l.disks["node-2/sda"], l.writes["node-2/sda"] = 9000, 0.1
	l.expect(l.step(3), fault(node("node-2"), aiops.PlatformWriteStalled, critical))

	l = newLab(t, "node-1", "node-1", "node-2")
	l.step(5)
	l.disks["node-2/sda"], l.writes["node-2/sda"] = 0, 0
	l.step(20)
	l.disks["node-2/sda"], l.writes["node-2/sda"] = 9000, 0.01
	l.expect(l.step(10))
}

// 节点指标整个停住（ClickHouse 断了，送来的一直是同一份）、或都没有磁盘：说没有节点指标，不写正常；出着的事先留着
func TestDisk_MetricsStuck(t *testing.T) {
	l := stalledLab(t)
	l.metricsAt = l.now
	l.expect(l.step(10), fault(node("node-2"), aiops.PlatformWriteStalled, critical))
	l.expectRow(diskRow, model.ToneUnknown, model.PlatformDiskNoData)

	l = newLab(t, "node-1", "node-1", "node-2")
	snap := l.snapshot()
	for i := range snap.OTel.MetricsNodes {
		snap.OTel.MetricsNodes[i].Disks = nil
	}
	l.tracker.Observe("c", snap, nil, l.now)
	l.expectRow(diskRow, model.ToneUnknown, model.PlatformDiskNoData)
}

// 只有一台没有磁盘指标：写是哪台，不说都正常；不就绪的那台不提
func TestDisk_OneNodeWithoutMetrics(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3")
	l.noMetrics["node-3"] = true
	l.expect(l.step(3))
	if r := l.expectRow(diskRow, model.ToneUnknown, model.PlatformDiskPartial); r.Text.Params["node"] != "node-3" {
		t.Errorf("%+v", r)
	}
	l.away["node-3"] = true
	l.step(1)
	l.expectRow(diskRow, model.ToneOK, model.PlatformDiskOK)
}
