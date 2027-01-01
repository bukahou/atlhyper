package platformhealth

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

const (
	flush = model.DiskMeasureFlush
	write = model.DiskMeasureWrite
)

func (l *lab) expectMeasure(tone model.Tone, code, measure string, ms float64) {
	l.t.Helper()
	if r := l.expectRow(diskRow, tone, code); r.Text.Params["measure"] != measure || r.Text.Params["ms"] != ms {
		l.t.Errorf("看的是哪个数：%+v，应为 %s %v", r.Text.Params, measure, ms)
	}
}

// 有刷写就看刷写：盘卡住时写入可以一点不慢（进了盘自己的缓存就算写完）。一分钟只刷得成七次也算；说清用的是哪个数、多长的平均
func TestDiskFlush_Stalled(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.flush = true
	l.step(4)
	l.expectMeasure(model.ToneOK, model.PlatformDiskOK, flush, 0.4)
	l.flushes["node-1/sda"] = &metrics.DiskFlush{AwaitMs: 7798, PerMinute: 7}
	l.expect(l.step(2))
	l.expectMeasure(model.ToneWarn, model.PlatformDiskPending, flush, 7798)
	got := l.step(1)
	l.expect(got, fault(node("node-1"), aiops.PlatformWriteStalled, critical))
	l.expectMeasure(model.ToneCrit, model.PlatformDiskSlow, flush, 7798)
	if got[0].Detail != "node-1 的 sda 刷写平均要 7.8 秒（最近 1 分钟平均）" {
		t.Error(got[0].Detail)
	}
	delete(l.flushes, "node-1/sda")
	l.expect(l.step(1))
}

// 写入慢、刷写不慢：大量写入在排队，不算。平时快的盘刷写过 100 毫秒满 2 分钟是「高」
func TestDiskFlush_OverWrites(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.flush = true
	l.disks["node-1/sda"] = 5000
	l.expect(l.step(10))
	l.flushes["node-1/sda"] = &metrics.DiskFlush{AwaitMs: 180, PerMinute: 300}
	l.expect(l.step(4))
	l.expect(l.step(1), fault(node("node-1"), aiops.PlatformWriteSlow, high))
}

// 没有这个数、从来不刷、刷得太少的盘：照旧看写入平均
func TestDiskFlush_FallsBackToWrites(t *testing.T) {
	for name, f := range map[string]*metrics.DiskFlush{"没有这个数": nil, "从来不刷": {}, "刷得太少": {AwaitMs: 0.4, PerMinute: 5}, "刷得太少、每次都慢": {AwaitMs: 3000, PerMinute: 2}} {
		l := newLab(t, "node-1", "node-1", "node-2")
		l.flush = true
		l.flushes["node-2/sda"] = f
		l.disks["node-2/sda"] = 6
		l.expect(l.step(4))
		l.expectMeasure(model.ToneOK, model.PlatformDiskOK, write, 6)
		l.disks["node-2/sda"] = 7798
		got := l.step(3)
		l.expect(got, fault(node("node-2"), aiops.PlatformWriteStalled, critical))
		if got[0].Detail != "node-2 的 sda 写入平均要 7.8 秒（最近 5 分钟平均）" {
			t.Errorf("%s：%s", name, got[0].Detail)
		}
	}
}

// 平时刷得少、偶尔一分钟多刷几次的盘：不因为那一次就停下来等刷写，写入慢照样马上看得到
func TestDiskFlush_OneBusyMinute(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.flushes["node-2/sda"] = &metrics.DiskFlush{AwaitMs: 0.4, PerMinute: 5}
	l.step(4)
	l.flushes["node-2/sda"] = &metrics.DiskFlush{AwaitMs: 0.4, PerMinute: 20}
	l.step(1)
	l.flushes["node-2/sda"] = &metrics.DiskFlush{AwaitMs: 0.4, PerMinute: 5}
	l.disks["node-2/sda"] = 7798
	l.expect(l.step(3), fault(node("node-2"), aiops.PlatformWriteStalled, critical))
}

// 出事之后刷写没有新的数了（一次都刷不成、或采集器那边断了）：写入看着快也不当成好了；太久还没有才改看写入
func TestDiskFlush_LostWhileStalled(t *testing.T) {
	for name, lost := range map[string]*metrics.DiskFlush{"没有这个数": nil, "一次都刷不成": {}} {
		l := newLab(t, "node-1", "node-1", "node-2")
		l.flush = true
		l.step(4)
		l.flushes["node-1/sda"] = &metrics.DiskFlush{AwaitMs: 7798, PerMinute: 7}
		l.step(3)
		l.flushes["node-1/sda"] = lost
		for range 7 {
			l.expect(l.step(1), fault(node("node-1"), aiops.PlatformWriteStalled, critical))
		}
		if r := l.expectRow(diskRow, model.ToneUnknown, model.PlatformDiskLost); r.Text.Params["measure"] != flush {
			t.Errorf("%s：%+v", name, r.Text.Params)
		}
		l.expect(l.step(25))
		l.expectRow(diskRow, model.ToneOK, model.PlatformDiskOK)
	}
}

// 本来就刷得不多的盘，卡过之后又刷得成、每次都很快：就是好了，不说成「现在没有新的读数」
func TestDiskFlush_RecoversWithFewFlushes(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.flushes["node-1/sda"] = &metrics.DiskFlush{AwaitMs: 0.4, PerMinute: 11}
	l.step(4)
	l.flushes["node-1/sda"] = &metrics.DiskFlush{AwaitMs: 7798, PerMinute: 7}
	l.expect(l.step(3), fault(node("node-1"), aiops.PlatformWriteStalled, critical))
	l.flushes["node-1/sda"] = &metrics.DiskFlush{AwaitMs: 0.4, PerMinute: 6}
	l.expect(l.step(1))
	l.step(8)
	l.expectRow(diskRow, model.ToneOK, model.PlatformDiskOK)
}

// 偶尔一轮没有刷写：那一轮不改看写入，过线的时长也不重数
func TestDiskFlush_OneRoundMissing(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.flush = true
	l.step(4)
	slow := &metrics.DiskFlush{AwaitMs: 200, PerMinute: 300}
	l.flushes["node-1/sda"] = slow
	l.step(2)
	l.flushes["node-1/sda"] = nil
	l.expect(l.step(1))
	l.expectMeasure(model.ToneWarn, model.PlatformDiskPending, flush, 200)
	l.flushes["node-1/sda"] = slow
	l.expect(l.step(2), fault(node("node-1"), aiops.PlatformWriteSlow, high))
}

// 采集器更新、开始有刷写：平时多快按刷写重新看（刷写平时就慢的盘不按「高」那条线判）；写入正判着出事、刷写也慢的接着算同一处
func TestDiskFlush_StartsArriving(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.step(6)
	l.flush = true
	l.flushes["node-1/sda"] = &metrics.DiskFlush{AwaitMs: 300, PerMinute: 60}
	l.expect(l.step(20))
	l.expectMeasure(model.ToneOK, model.PlatformDiskOK, flush, 300)

	l = stalledLab(t)
	l.flush = true
	l.flushes["node-2/sda"] = &metrics.DiskFlush{AwaitMs: 2500, PerMinute: 20}
	l.expect(l.step(1), fault(node("node-2"), aiops.PlatformWriteStalled, critical))
	l.expectMeasure(model.ToneCrit, model.PlatformDiskSlow, flush, 2500)
}
