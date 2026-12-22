package loggap

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

var t0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// feed 从 from 起每 30 秒看一次快照，看 d 这么久；日志每 every 来一次（日志最新时刻是最近一次来的时刻）
func feed(m *Memory, cluster string, from time.Time, d, every time.Duration) time.Time {
	now := from
	for ; !now.After(from.Add(d)); now = now.Add(30 * time.Second) {
		logsAt := from.Add(now.Sub(from) / every * every)
		m.Observe(cluster, logsAt, now)
	}
	return now.Add(-30 * time.Second)
}

// 日志每 20 分钟来一次、看满一天：学满，平时最长的空档 20 分钟
func TestMemory_LearnsUsualGap(t *testing.T) {
	m := NewGapMemory()
	last := feed(m, "cluster-a", t0, Window, 20*time.Minute)
	got := m.UsualGap("cluster-a", last)
	if !got.Learned || got.MaxGap != 20*time.Minute {
		t.Fatalf("%+v", got)
	}
	// 还没看满一天：没学满（主控刚启动）
	m2 := NewGapMemory()
	last = feed(m2, "cluster-a", t0, 6*time.Hour, 20*time.Minute)
	if got := m2.UsualGap("cluster-a", last); got.Learned || got.MaxGap != 20*time.Minute {
		t.Fatalf("看了 6 小时：%+v", got)
	}
	// 别的集群没看过
	if got := m.UsualGap("cluster-b", last); got.Learned || got.MaxGap != 0 {
		t.Fatalf("没看过的集群：%+v", got)
	}
}

// 中间断开超过 5 分钟（Agent 断了 / 主控卡住）：那一段推进不当空档记，连续看着的计时从头来
func TestMemory_WatchBreakRestartsLearning(t *testing.T) {
	m := NewGapMemory()
	last := feed(m, "cluster-a", t0, Window, 5*time.Minute)
	// 断开 3 小时后再看到：日志最新时刻跳了 3 小时
	resume := last.Add(3 * time.Hour)
	m.Observe("cluster-a", resume, resume)
	got := m.UsualGap("cluster-a", resume)
	if got.Learned || got.MaxGap != 5*time.Minute {
		t.Fatalf("断开过：%+v", got)
	}
	// 再看满一天才算学满
	last = feed(m, "cluster-a", resume, Window, 5*time.Minute)
	if got := m.UsualGap("cluster-a", last); !got.Learned {
		t.Fatalf("又看满一天：%+v", got)
	}
	// 最近没看着（超过 5 分钟没快照）：不给
	if got := m.UsualGap("cluster-a", last.Add(10*time.Minute)); got.Learned {
		t.Fatalf("最近没看着：%+v", got)
	}
}

// 只记最近一天的空档：一天前那次 2 小时的空档过了窗口就忘
func TestMemory_ForgetsOldGaps(t *testing.T) {
	m := NewGapMemory()
	last := feed(m, "cluster-a", t0, 2*time.Hour, 2*time.Hour) // 第一次推进在 2 小时后：空档 2 小时
	if got := m.UsualGap("cluster-a", last); got.MaxGap != 2*time.Hour {
		t.Fatalf("%+v", got)
	}
	last = feed(m, "cluster-a", last, Window+time.Hour, 10*time.Minute)
	if got := m.UsualGap("cluster-a", last); !got.Learned || got.MaxGap != 10*time.Minute {
		t.Fatalf("一天前的空档过了窗口：%+v", got)
	}
}

// 这一轮没报日志最新时刻（零值）：不记，也不当作看着
func TestMemory_ZeroLogsAtIgnored(t *testing.T) {
	m := NewGapMemory()
	m.Observe("cluster-a", time.Time{}, t0)
	if got := m.UsualGap("cluster-a", t0); got.Learned || got.MaxGap != 0 || len(got.Services) != 0 {
		t.Fatalf("%+v", got)
	}
}

// 快照进来时记下这一轮的日志最新时刻（不改快照）；不带新鲜度的快照不记
func TestMemory_EnrichSnapshotObserves(t *testing.T) {
	m := NewGapMemory()
	m.now = func() time.Time { return t0 }
	m.EnrichSnapshot("cluster-a", &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{LogsAt: t0.Add(-time.Minute)}}})
	m.EnrichSnapshot("cluster-b", &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}})
	m.EnrichSnapshot("cluster-c", nil)
	if _, ok := m.clusters["cluster-a"]; !ok || len(m.clusters) != 1 {
		t.Fatalf("%v", m.clusters)
	}
}
