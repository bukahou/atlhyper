package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/loggap"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// logsStatus 指标与链路都在来、日志 lag 之前最后一次来时，日志一项的状态
func logsStatus(t *testing.T, lag time.Duration, usual loggap.Baseline) model.FreshnessStatus {
	t.Helper()
	resp := freshnessOf(&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{
		MetricsAt: freshnessNow.Add(-10 * time.Second), TracesAt: freshnessNow.Add(-20 * time.Second), LogsAt: freshnessNow.Add(-lag),
	}}}, freshnessNow, usual)
	return findSignal(t, resp, "logs").Status
}

// 本来就少打日志：平时最长的空档 40 分钟，现在 30 分钟没来 ⇒ 不算断流（idle）
func TestFreshness_SparseLogsNotSilent(t *testing.T) {
	if got := logsStatus(t, 30*time.Minute, loggap.Baseline{Learned: true, MaxGap: 40 * time.Minute}); got != model.FreshnessIdle {
		t.Fatalf("在平时的空档以内：%q", got)
	}
}

// 真断了：平时最长的空档 10 分钟，现在 30 分钟没来 ⇒ 断流（silent）
func TestFreshness_LogsBeyondUsualGapSilent(t *testing.T) {
	if got := logsStatus(t, 30*time.Minute, loggap.Baseline{Learned: true, MaxGap: 10 * time.Minute}); got != model.FreshnessSilent {
		t.Fatalf("超过平时的空档：%q", got)
	}
	// 没超过 15 分钟仍是 live，不看平时的空档
	if got := logsStatus(t, 5*time.Minute, loggap.Baseline{Learned: true, MaxGap: time.Minute}); got != model.FreshnessLive {
		t.Fatalf("5 分钟：%q", got)
	}
}

// 主控刚启动（还没学满一天）：几个集群日志都超过 15 分钟没来，一个都不判断流
func TestFreshness_NotLearnedAfterRestartNotSilent(t *testing.T) {
	mem := loggap.NewGapMemory()
	for _, c := range []string{"cluster-a", "cluster-b", "cluster-c"} {
		mem.Observe(c, freshnessNow.Add(-time.Hour), freshnessNow.Add(-time.Minute))
		if got := logsStatus(t, time.Hour, mem.UsualGap(c, freshnessNow)); got != model.FreshnessIdle {
			t.Errorf("%s 刚开始看：%q", c, got)
		}
	}
}

// 从快照学：本来每 30 分钟来一次日志的集群，看满一天后 25 分钟没来不算断流；每分钟都来的集群 25 分钟没来算断流
func TestFreshness_LearnedFromSnapshots(t *testing.T) {
	stop := freshnessNow.Add(-25 * time.Minute) // 最后一条日志
	start := stop.Add(-loggap.Window - 30*time.Minute)
	for _, c := range []struct {
		every time.Duration
		want  model.FreshnessStatus
	}{{30 * time.Minute, model.FreshnessIdle}, {time.Minute, model.FreshnessSilent}} {
		mem := loggap.NewGapMemory()
		var logsAt time.Time
		for now := start; !now.After(freshnessNow); now = now.Add(30 * time.Second) {
			if !now.After(stop) {
				logsAt = start.Add(now.Sub(start) / c.every * c.every)
			}
			mem.Observe("cluster-a", logsAt, now)
		}
		if got := logsStatus(t, freshnessNow.Sub(logsAt), mem.UsualGap("cluster-a", freshnessNow)); got != c.want || !logsAt.Equal(stop) {
			t.Errorf("每 %s 来一次：%q（最后一条 %s）", c.every, got, logsAt)
		}
	}
}
