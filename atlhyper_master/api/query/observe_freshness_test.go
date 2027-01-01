package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

func freshnessSvc(t *testing.T, f *cluster.SignalFreshness) *OTelQuery {
	t.Helper()
	return &OTelQuery{store: &querytest.MockStoreForOverview{
		Snapshots: map[string]*cluster.ClusterSnapshot{
			"c1": {OTel: &cluster.OTelSnapshot{Freshness: f}},
		},
	}}
}

func findSignal(t *testing.T, resp *model.FreshnessResponse, name string) model.SignalFreshnessItem {
	t.Helper()
	for _, s := range resp.Signals {
		if s.Signal == name {
			return s
		}
	}
	t.Fatalf("signal %s not found", name)
	return model.SignalFreshnessItem{}
}

// 全部新鲜 —— 正常运行时的样子
func TestGetSignalFreshness_AllLive(t *testing.T) {
	now := time.Now()
	svc := freshnessSvc(t, &cluster.SignalFreshness{
		MetricsAt: now.Add(-10 * time.Second),
		TracesAt:  now.Add(-30 * time.Second),
		LogsAt:    now.Add(-25 * time.Second),
	})
	resp, err := svc.GetSignalFreshness(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"metrics", "traces", "logs"} {
		if s := findSignal(t, resp, name); s.Status != model.FreshnessLive {
			t.Errorf("%s = %q，期望 live", name, s.Status)
		}
	}
	if !resp.CollectorHealthy {
		t.Error("metrics 新鲜时采集链路应视为健康")
	}
}

// 关键用例：traces/logs 停了但 metrics 还在 —— 是没人访问，不是故障。
// 2026-08-24 实测就是这个情况：traces 停 78 分钟，查了 ingress 计数才确认
// 近 80 分钟只有 1 个请求。页面必须能自己说清楚，不该让人去查 ClickHouse。
func TestGetSignalFreshness_IdleNotStale(t *testing.T) {
	now := time.Now()
	svc := freshnessSvc(t, &cluster.SignalFreshness{
		MetricsAt: now.Add(-12 * time.Second),
		TracesAt:  now.Add(-78 * time.Minute),
		LogsAt:    now.Add(-78 * time.Minute),
	})
	resp, _ := svc.GetSignalFreshness(context.Background(), "c1")

	if s := findSignal(t, resp, "metrics"); s.Status != model.FreshnessLive {
		t.Errorf("metrics = %q，期望 live", s.Status)
	}
	for _, name := range []string{"traces", "logs"} {
		s := findSignal(t, resp, name)
		if s.Status != model.FreshnessIdle {
			t.Errorf("%s = %q，期望 idle（没有流量，不是故障）", name, s.Status)
		}
		if s.LagSeconds < 4600 || s.LagSeconds > 4800 {
			t.Errorf("%s lag = %d，期望约 4680", name, s.LagSeconds)
		}
	}
	if !resp.CollectorHealthy {
		t.Error("metrics 仍在流动时采集链路是健康的")
	}
}

// metrics 也停了 —— 拉取式信号断了只能是采集链路出问题
func TestGetSignalFreshness_StaleWhenMetricsDown(t *testing.T) {
	now := time.Now()
	svc := freshnessSvc(t, &cluster.SignalFreshness{
		MetricsAt: now.Add(-20 * time.Minute),
		TracesAt:  now.Add(-30 * time.Minute),
		LogsAt:    now.Add(-30 * time.Minute),
	})
	resp, _ := svc.GetSignalFreshness(context.Background(), "c1")
	for _, name := range []string{"metrics", "traces", "logs"} {
		if s := findSignal(t, resp, name); s.Status != model.FreshnessStale {
			t.Errorf("%s = %q，期望 stale（采集异常）", name, s.Status)
		}
	}
	if resp.CollectorHealthy {
		t.Error("metrics 停了，采集链路不该报健康")
	}
}

// 零值时间 = 从来没有过数据，与「有过但停了」是两回事
func TestGetSignalFreshness_Absent(t *testing.T) {
	now := time.Now()
	svc := freshnessSvc(t, &cluster.SignalFreshness{
		MetricsAt: now.Add(-10 * time.Second),
		// traces / logs 为零值
	})
	resp, _ := svc.GetSignalFreshness(context.Background(), "c1")
	for _, name := range []string{"traces", "logs"} {
		s := findSignal(t, resp, name)
		if s.Status != model.FreshnessAbsent {
			t.Errorf("%s = %q，期望 absent", name, s.Status)
		}
		if s.LastDataAt != "" {
			t.Errorf("%s 不该有 lastDataAt: %q", name, s.LastDataAt)
		}
	}
}

// 旧版 Agent 不上报 Freshness —— 返回 absent 而不是报错或假装健康
func TestGetSignalFreshness_NilFromOldAgent(t *testing.T) {
	svc := freshnessSvc(t, nil)
	resp, err := svc.GetSignalFreshness(context.Background(), "c1")
	if err != nil {
		t.Fatalf("旧版 Agent 不该导致报错: %v", err)
	}
	if len(resp.Signals) != 5 {
		t.Fatalf("仍应返回五个信号，得到 %d", len(resp.Signals))
	}
	for _, s := range resp.Signals {
		if s.Status != model.FreshnessAbsent {
			t.Errorf("%s = %q，期望 absent", s.Signal, s.Status)
		}
	}
}

// 快照不存在（集群刚接入）
func TestGetSignalFreshness_NoSnapshot(t *testing.T) {
	svc := &OTelQuery{store: &querytest.MockStoreForOverview{}}
	resp, err := svc.GetSignalFreshness(context.Background(), "nope")
	if err != nil {
		t.Fatalf("缺快照不该报错: %v", err)
	}
	if len(resp.Signals) != 5 {
		t.Errorf("期望五个信号占位，得到 %d", len(resp.Signals))
	}
	if resp.Headline.Status != model.FreshnessAbsent || resp.Headline.At != nil {
		t.Errorf("没有快照时顶栏应为 absent：%+v", resp.Headline)
	}
}

// SLO 取最近一个有流量的点；K8s 取快照的采集时间，顶栏跟它走
func TestGetSignalFreshness_SLOAndK8s(t *testing.T) {
	now := time.Now()
	withTraffic := now.Add(-3 * time.Minute)
	snap := func(fetched time.Time) *OTelQuery {
		return &OTelQuery{store: &querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": {
			FetchedAt: fetched,
			OTel: &cluster.OTelSnapshot{
				Freshness: &cluster.SignalFreshness{MetricsAt: now.Add(-20 * time.Second)},
				SLOTimeSeries: []cluster.SLOServiceTimeSeries{{ServiceName: "web", Points: []cluster.SLOTimePoint{
					{Timestamp: withTraffic, RPS: 1.5},
					{Timestamp: now.Add(-time.Minute), RPS: 0},
				}}},
			},
		}}}}
	}
	resp, err := snap(now.Add(-30*time.Second)).GetSignalFreshness(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	slo := findSignal(t, resp, "slo")
	if slo.Status != model.FreshnessLive || slo.LastDataAt != withTraffic.UTC().Format(time.RFC3339) {
		t.Errorf("slo = %+v", slo)
	}
	if k := findSignal(t, resp, "k8s"); k.Status != model.FreshnessLive {
		t.Errorf("k8s = %+v", k)
	}
	if resp.Headline.Status != model.FreshnessLive || resp.Headline.At == nil {
		t.Errorf("headline = %+v", resp.Headline)
	}

	resp, _ = snap(now.Add(-5*time.Minute)).GetSignalFreshness(context.Background(), "c1")
	if k := findSignal(t, resp, "k8s"); k.Status != model.FreshnessStale {
		t.Errorf("快照 5 分钟没更新应为 stale：%+v", k)
	}
	if resp.Headline.Status != model.FreshnessStale {
		t.Errorf("顶栏跟 K8s 走：%+v", resp.Headline)
	}
}

// 最早还留着的时间：有就带上（UTC 的 RFC 3339），查不到为 null（不编）
func TestGetSignalFreshness_EarliestAt(t *testing.T) {
	at := time.Date(2026, 11, 27, 3, 0, 0, 0, time.FixedZone("JST", 9*3600))
	resp, err := freshnessSvc(t, &cluster.SignalFreshness{MetricsAt: time.Now(), EarliestAt: at}).GetSignalFreshness(context.Background(), "c1")
	if err != nil || resp.EarliestAt == nil || *resp.EarliestAt != "2026-11-26T18:00:00Z" {
		t.Errorf("最早时间：%v %v", resp.EarliestAt, err)
	}
	if resp, _ := freshnessSvc(t, &cluster.SignalFreshness{MetricsAt: time.Now()}).GetSignalFreshness(context.Background(), "c1"); resp.EarliestAt != nil {
		t.Errorf("查不到时为 null：%v", *resp.EarliestAt)
	}
}

// 阈值边界（固定时钟）：离上一次数据正好等于阈值的仍算新鲜，超过 1 秒才算断
func TestGetSignalFreshness_LagAtThresholdStillLive(t *testing.T) {
	now := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
	cases := []struct {
		name       string
		lag        time.Duration
		staleAfter time.Duration
		healthy    bool
		want       model.FreshnessStatus
	}{
		{"指标正好 5 分钟：新鲜", metricsStaleAfter, metricsStaleAfter, false, model.FreshnessLive},
		{"指标 5 分 1 秒、采集链路坏了：断了", metricsStaleAfter + time.Second, metricsStaleAfter, false, model.FreshnessStale},
		{"链路正好 15 分钟：新鲜", eventStaleAfter, eventStaleAfter, true, model.FreshnessLive},
		{"链路 15 分 1 秒、采集链路正常：没有请求", eventStaleAfter + time.Second, eventStaleAfter, true, model.FreshnessIdle},
	}
	for _, c := range cases {
		got := buildFreshnessItem("x", now.Add(-c.lag), now, c.staleAfter, c.healthy)
		if got.Status != c.want || got.LagSeconds != int64(c.lag.Seconds()) {
			t.Errorf("%s：%s / 滞后 %d 秒，要 %s / %d 秒", c.name, got.Status, got.LagSeconds, c.want, int64(c.lag.Seconds()))
		}
	}
}
