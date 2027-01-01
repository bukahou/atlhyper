package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/loggap"
	"AtlHyper/atlhyper_master/shared/model"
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
		"正好现在":     {0, model.FreshnessLive},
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
		"链路还在来":  {freshnessNow.Add(-20 * time.Second), model.FreshnessSilent},
		"链路也停了":  {freshnessNow.Add(-time.Hour), model.FreshnessIdle},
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
		"超前 61 秒": {61 * time.Second, false},
		"超前 60 秒": {60 * time.Second, true},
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

// 最早的数据之前为什么没有：离现在快到（那张表自己的）保留期那么久的是过了保留期；差得多的是那时还没有数据（刚装好）；
// 没设保留期的不会删；旧版 Agent 不报保留期时按默认的 7 天；查不到最早时间时不说原因
func TestFreshness_EarliestReason(t *testing.T) {
	days := func(n int64) *int64 { s := n * 24 * 3600; return &s }
	const day = 24 * time.Hour
	for name, tc := range map[string]struct {
		age       time.Duration // 最早的数据离现在多久；0 = 查不到
		retention *int64
		want      string
	}{
		"刚装好 10 分钟":          {10 * time.Minute, days(7), model.EarliestStarted},
		"收了 3 天，留 7 天":       {3 * day, days(7), model.EarliestStarted},
		"收了 3 天，只留 3 天":      {3 * day, days(3), model.EarliestExpired},
		"顶着 7 天的边界":          {7*day - 30*time.Minute, days(7), model.EarliestExpired},
		"按天删，比 7 天还多一截":      {7*day + 20*time.Hour, days(7), model.EarliestExpired},
		"没设保留期":              {400 * day, days(0), model.EarliestStarted},
		"旧版 Agent，收了 3 天":    {3 * day, nil, model.EarliestStarted},
		"旧版 Agent，顶着 7 天的边界": {7 * day, nil, model.EarliestExpired},
		"查不到最早时间":            {0, days(7), ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := &cluster.SignalFreshness{MetricsAt: freshnessNow, EarliestRetentionSeconds: tc.retention}
			if tc.age > 0 {
				f.EarliestAt = freshnessNow.Add(-tc.age)
			}
			resp := freshnessOf(&cluster.ClusterSnapshot{FetchedAt: freshnessNow, OTel: &cluster.OTelSnapshot{Freshness: f}}, freshnessNow, loggap.Baseline{})
			if resp.EarliestReason != tc.want || (resp.EarliestAt == nil) != (tc.want == "") {
				t.Errorf("%q（最早 %v），要 %q", resp.EarliestReason, resp.EarliestAt, tc.want)
			}
		})
	}
}

// 集群的时钟慢五分半：各信号照集群自己的钟判，仍是新鲜的；写出去的时刻换成主控的，另外写差多少
func TestFreshness_SlowClusterClock(t *testing.T) {
	const behind = 330 * time.Second
	there := freshnessNow.Add(-behind)
	snap := &cluster.ClusterSnapshot{FetchedAt: there.Add(-5 * time.Second), OTel: &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{MetricsAt: there.Add(-20 * time.Second), TracesAt: there.Add(-30 * time.Second)}}}
	resp := shiftFreshness(freshnessOf(snap, freshnessNow.Add(-behind), loggap.Baseline{}), behind)
	if m := findSignal(t, resp, "metrics"); m.Status != model.FreshnessLive || m.LastDataAt != freshnessNow.Add(-20*time.Second).Format(time.RFC3339) || !resp.CollectorHealthy {
		t.Errorf("指标：得 %+v", m)
	}
	if resp.Headline.Status != model.FreshnessLive || *resp.Headline.At != freshnessNow.Add(-5*time.Second).Format(time.RFC3339) || *resp.ClockBehindSeconds != 330 {
		t.Errorf("顶栏：得 %+v，差 %v 秒", resp.Headline, *resp.ClockBehindSeconds)
	}
}
