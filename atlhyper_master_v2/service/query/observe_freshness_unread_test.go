package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

type gapState struct{ telemetrygap.State }

func (g gapState) Current(string) (telemetrygap.State, bool) { return g.State, true }

func unread(last time.Time, unavailable bool) *cluster.OTelSnapshot {
	otel := &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{}}
	for _, kind := range []string{cluster.OTelSignalNodeMetrics, cluster.OTelSignalAPMServices, cluster.OTelSignalLogs, cluster.OTelSignalIngressSLO} {
		otel.StaleSignals = append(otel.StaleSignals, cluster.StaleKind{Kind: kind, LastSuccessAt: last, Unavailable: unavailable})
	}
	return otel
}

// 存储查不了：是断了，不是从来没有过数据（页面对后者说的是怎么接入）。
// 刚失败一两轮、手里还有上一份的不急着说断；还没就绪过的当场就说，知道最后一条在什么时候的写上
func TestGetSignalFreshness_StoreCannotBeQueried(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	long, just := now.Add(-20*time.Minute), now.Add(-30*time.Second)
	for name, tc := range map[string]struct {
		otel          *cluster.OTelSnapshot
		gap           telemetrygap.State
		status        model.FreshnessStatus
		metrics, logs string // 写着的最后时刻
	}{
		"查不了二十分钟，沿用着上一份":   {unread(long, false), telemetrygap.State{}, model.FreshnessStale, long.Format(time.RFC3339), long.Format(time.RFC3339)},
		"刚有一轮没查成":          {unread(just, false), telemetrygap.State{}, model.FreshnessLive, just.Format(time.RFC3339), just.Format(time.RFC3339)},
		"存储还没就绪，知道以前到哪一刻":  {unread(time.Time{}, true), telemetrygap.State{LastDataAt: just}, model.FreshnessStale, just.Format(time.RFC3339), ""},
		"存储还没就绪，不知道以前有没有过": {unread(time.Time{}, true), telemetrygap.State{LastDataAt: just, NeverRead: true}, model.FreshnessStale, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			q := &OTelQuery{telemetry: gapState{tc.gap}, store: &mockStoreForOverview{snapshots: map[string]*cluster.ClusterSnapshot{
				"c1": {FetchedAt: now, Telemetry: cluster.TelemetryClickHouse, OTel: tc.otel}}}}
			resp, err := q.GetSignalFreshness(context.Background(), "c1")
			if err != nil {
				t.Fatal(err)
			}
			for _, signal := range []string{"metrics", "traces", "logs", "slo"} {
				if s := findSignal(t, resp, signal); s.Status != tc.status {
					t.Errorf("%s = %q，要 %q", signal, s.Status, tc.status)
				}
			}
			if m, l := findSignal(t, resp, "metrics").LastDataAt, findSignal(t, resp, "logs").LastDataAt; m != tc.metrics || l != tc.logs {
				t.Errorf("最后的时刻：指标 %q、日志 %q，要 %q、%q", m, l, tc.metrics, tc.logs)
			}
			if resp.CollectorHealthy != (tc.status == model.FreshnessLive) {
				t.Errorf("采集在不在更新 = %v", resp.CollectorHealthy)
			}
			if resp.Headline.Status != model.FreshnessLive {
				t.Errorf("K8s 的状态照常，得 %q", resp.Headline.Status)
			}
		})
	}
}
