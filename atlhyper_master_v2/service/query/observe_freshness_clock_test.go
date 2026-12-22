package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/loggap"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

var freshnessNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// 数据时刻比主控现在还晚、超过容许的时钟偏差：不算新鲜，单列时钟异常；偏差在容许内照常新鲜
func TestFreshnessItem_FutureTimeIsClockSkew(t *testing.T) {
	for name, tc := range map[string]struct {
		ahead time.Duration
		want  model.FreshnessStatus
	}{
		"超前 10 分钟": {10 * time.Minute, model.FreshnessClockSkew},
		"超前 61 秒":  {61 * time.Second, model.FreshnessClockSkew},
		"超前 60 秒":  {60 * time.Second, model.FreshnessLive},
		"正好现在":    {0, model.FreshnessLive},
	} {
		t.Run(name, func(t *testing.T) {
			got := buildFreshnessItem("metrics", freshnessNow.Add(tc.ahead), freshnessNow, metricsStaleAfter, false)
			if got.Status != tc.want {
				t.Errorf("超前 %s：%q，应为 %q", tc.ahead, got.Status, tc.want)
			}
		})
	}
}

// 指标超前 10 分钟时不能拿它证明采集链路健康：日志一小时没来按断了算，不说成没有请求
func TestFreshness_SkewedMetricsDoNotProveCollector(t *testing.T) {
	resp := freshnessOf(&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{
		MetricsAt: freshnessNow.Add(10 * time.Minute), TracesAt: freshnessNow.Add(-time.Hour), LogsAt: freshnessNow.Add(-time.Hour),
	}}}, freshnessNow, loggap.Baseline{})
	if resp.CollectorHealthy {
		t.Error("时钟异常的指标不能证明采集链路健康")
	}
	for _, name := range []string{"traces", "logs"} {
		if s := findSignal(t, resp, name); s.Status != model.FreshnessStale {
			t.Errorf("%s = %q，应为 stale", name, s.Status)
		}
	}
}

// 只有日志停了（链路还在来）、且比这个集群平时最长的空档（学满了的，10 分钟）还长：断流（silent）；链路与日志都停了是 idle
func TestFreshness_LogsSilentWhileTracesFlow(t *testing.T) {
	usual := loggap.Baseline{Learned: true, MaxGap: 10 * time.Minute}
	for name, tc := range map[string]struct {
		tracesAt time.Time
		want     model.FreshnessStatus
	}{
		"链路还在来":   {freshnessNow.Add(-20 * time.Second), model.FreshnessSilent},
		"链路也停了":   {freshnessNow.Add(-time.Hour), model.FreshnessIdle},
		"链路从没有过": {time.Time{}, model.FreshnessIdle},
	} {
		t.Run(name, func(t *testing.T) {
			resp := freshnessOf(&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{
				MetricsAt: freshnessNow.Add(-10 * time.Second), TracesAt: tc.tracesAt, LogsAt: freshnessNow.Add(-time.Hour),
			}}}, freshnessNow, usual)
			if s := findSignal(t, resp, "logs"); s.Status != tc.want {
				t.Errorf("logs = %q，应为 %q", s.Status, tc.want)
			}
		})
	}
}

// 保留期的最早时间比主控现在还晚、超过容许的时钟偏差：不当作有效的下界（给 null）；在容许内、或在过去的照常给（阳性对照）
func TestFreshness_FutureEarliestAtDropped(t *testing.T) {
	for name, tc := range map[string]struct {
		ahead time.Duration
		kept  bool
	}{
		"超前 1 小时": {time.Hour, false},
		"超前 61 秒":  {61 * time.Second, false},
		"超前 60 秒":  {60 * time.Second, true},
		"一天前":     {-24 * time.Hour, true},
	} {
		t.Run(name, func(t *testing.T) {
			resp := freshnessOf(&cluster.ClusterSnapshot{FetchedAt: freshnessNow, OTel: &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{
				MetricsAt: freshnessNow, EarliestAt: freshnessNow.Add(tc.ahead),
			}}}, freshnessNow, loggap.Baseline{})
			if (resp.EarliestAt != nil) != tc.kept {
				t.Errorf("最早时间：%v，应%s", resp.EarliestAt, map[bool]string{true: "给", false: "为 null"}[tc.kept])
			}
		})
	}
}
