package core

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 采集器停了：查询成功、没有新数据，窗口走空之后服务从列表里消失。这不是好了，事件停在原样、服务的基线留着；
// 数据回来、真的好了之后才确认恢复。没接上断没断的判断时照旧会写成已恢复（阳性对照）
func TestOnSnapshot_CollectorStopped(t *testing.T) {
	const service = "shop/service/checkout@prod"
	start := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	stopped, back := start.Add(15*time.Minute), start.Add(75*time.Minute)
	for _, tc := range []struct {
		name   string
		memory *telemetrygap.Memory
		during []aiops.TransitionKind // 断着的一小时里的变化
		kept   bool                   // 服务的基线还在
	}{
		{"判得出断了", telemetrygap.NewMemory(), nil, true},
		{"没接上", nil, []aiops.TransitionKind{aiops.TransitionRecoveryStarted}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMergeEngine(t)
			m.engine.telemetry, m.clock = tc.memory, start
			m.engine.now = func() time.Time { return m.clock }
			m.scorer.SetClock(m.engine.now)
			var kinds []aiops.TransitionKind
			m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
				if tr.SubjectKey == service && tr.Kind != aiops.TransitionSeverityRaised {
					kinds = append(kinds, tr.Kind)
				}
			})
			play := func(until time.Time) []aiops.TransitionKind {
				kinds = nil
				for ; m.clock.Before(until); m.clock = m.clock.Add(30 * time.Second) {
					newest, failed := m.clock, int64(200)
					if !m.clock.Before(stopped) && m.clock.Before(back) {
						newest = stopped
					}
					if m.clock.After(back) {
						failed = 0
					}
					snap := crashScenario{}.snapshot(start, m.clock, false)
					snap.Telemetry = cluster.TelemetryClickHouse
					snap.Services = []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}}}
					snap.OTel = &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{MetricsAt: newest, TracesAt: newest}, APMServices: []apm.APMService{}}
					if m.clock.Sub(newest) < apm.SnapshotWindow {
						snap.OTel.APMServices = append(snap.OTel.APMServices, apm.APMService{Namespace: "shop", Name: "checkout", Environment: "prod", SpanCount: 1000, ErrorCount: failed,
							SuccessRate: 1 - float64(failed)/1000, P99Ms: 80, RPS: 1.1, LatestSpanUnixNano: newest.UnixNano()})
					}
					if err := m.store.SetSnapshot(mergeCluster, snap); err != nil {
						t.Fatal(err)
					}
					m.OnSnapshot(mergeCluster)
				}
				return kinds
			}
			if got := play(stopped); !slices.Equal(got, []aiops.TransitionKind{aiops.TransitionCreated, aiops.TransitionEscalated}) {
				t.Fatalf("断之前应开出并升级，得 %v", got)
			}
			if got := play(back); !slices.Equal(got, tc.during) {
				t.Errorf("断着的时候的变化 %v，要 %v", got, tc.during)
			}
			if kept := m.baselineCount(service, "apm_rps") > 0; kept != tc.kept {
				t.Errorf("服务的基线还在 = %v，要 %v", kept, tc.kept)
			}
			if tc.memory == nil {
				return
			}
			if got := play(back.Add(30 * time.Minute)); !slices.Equal(got, []aiops.TransitionKind{aiops.TransitionRecoveryStarted}) {
				t.Errorf("数据回来、好了之后应确认恢复，得 %v", got)
			}
		})
	}
}
