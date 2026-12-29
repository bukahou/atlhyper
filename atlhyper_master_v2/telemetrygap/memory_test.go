package telemetrygap

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

var t0 = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

func withOTel(otel *cluster.OTelSnapshot) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{Telemetry: cluster.TelemetryClickHouse, OTel: otel}
}

func dataAt(metricsAt, tracesAt time.Time) *cluster.ClusterSnapshot {
	return withOTel(&cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{MetricsAt: metricsAt, TracesAt: tracesAt}})
}

// queriesFail 库查不了：各信号的时刻都读不出来，节点指标沿用 last 那一份
func queriesFail(last time.Time) *cluster.ClusterSnapshot {
	return withOTel(&cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{}, StaleSignals: []cluster.StaleKind{{Kind: cluster.OTelSignalNodeMetrics, LastSuccessAt: last}}})
}

// play 每 30 秒收一份快照，从 t0 起放 d
func play(m *Memory, from time.Time, d time.Duration, snap func(now time.Time) *cluster.ClusterSnapshot) (last State) {
	for now := from; !now.After(from.Add(d)); now = now.Add(30 * time.Second) {
		last = m.Observe("east", snap(now), now)
	}
	return last
}

func TestObserve(t *testing.T) {
	oldAgent := func(nodes, services int) *cluster.ClusterSnapshot {
		return withOTel(&cluster.OTelSnapshot{MetricsNodes: make([]metrics.NodeMetrics, nodes), APMServices: make([]apm.APMService, services)})
	}
	for _, tc := range []struct {
		name          string
		snap          func(now time.Time) *cluster.ClusterSnapshot
		broken, query bool
		lastData      time.Time // 零 = 不核对
	}{
		{"一直有数据", func(now time.Time) *cluster.ClusterSnapshot { return dataAt(now, now) }, false, false, time.Time{}},
		{"没有请求，指标照样在来", func(now time.Time) *cluster.ClusterSnapshot { return dataAt(now, t0.Add(-9*time.Hour)) }, false, false, time.Time{}},
		{"采集器停了", func(time.Time) *cluster.ClusterSnapshot { return dataAt(t0, t0.Add(-time.Minute)) }, true, false, t0},
		{"指标停了，链路还在来", func(now time.Time) *cluster.ClusterSnapshot { return dataAt(t0, now) }, false, false, time.Time{}},
		{"库查不了", func(time.Time) *cluster.ClusterSnapshot { return queriesFail(t0.Add(-20 * time.Second)) }, true, true, t0.Add(-20 * time.Second)},
		{"存储一直没就绪，也不知道以前来没来过数据", func(time.Time) *cluster.ClusterSnapshot { return queriesFail(time.Time{}) }, true, true, t0},
		{"存储过了四分钟才就绪，还没有数据", func(now time.Time) *cluster.ClusterSnapshot {
			if now.Before(t0.Add(4 * time.Minute)) {
				return queriesFail(time.Time{})
			}
			return dataAt(time.Time{}, time.Time{})
		}, false, false, time.Time{}},
		{"刚装好，还没有数据", func(time.Time) *cluster.ClusterSnapshot { return dataAt(time.Time{}, time.Time{}) }, false, false, time.Time{}},
		{"没有装遥测", func(time.Time) *cluster.ClusterSnapshot {
			return &cluster.ClusterSnapshot{Telemetry: cluster.TelemetryNone}
		}, false, false, time.Time{}},
		{"第一次还没查完", func(time.Time) *cluster.ClusterSnapshot { return withOTel(nil) }, false, false, time.Time{}},
		{"集群的时钟慢六分钟", func(now time.Time) *cluster.ClusterSnapshot {
			snap := dataAt(now.Add(-6*time.Minute-20*time.Second), now.Add(-6*time.Minute))
			snap.FetchedAt = now.Add(-6 * time.Minute)
			return snap
		}, false, false, time.Time{}},
		{"集群的时钟慢六分钟，采集器停了", func(now time.Time) *cluster.ClusterSnapshot {
			snap := dataAt(t0.Add(-6*time.Minute), t0.Add(-6*time.Minute))
			snap.FetchedAt = now.Add(-6 * time.Minute)
			return snap
		}, true, false, t0},
		{"来源的钟快了一小时", func(now time.Time) *cluster.ClusterSnapshot { return dataAt(now.Add(time.Hour), now) }, false, false, time.Time{}},
		{"旧版 Agent：都没了", func(now time.Time) *cluster.ClusterSnapshot {
			if now.Equal(t0) {
				return oldAgent(3, 5)
			}
			return oldAgent(0, 0)
		}, true, false, t0},
		{"旧版 Agent：从没有过节点指标，夜里没有请求", func(now time.Time) *cluster.ClusterSnapshot {
			if now.Equal(t0) {
				return oldAgent(0, 5)
			}
			return oldAgent(0, 0)
		}, false, false, time.Time{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := play(NewMemory(), t0, 8*time.Minute, tc.snap)
			if got.Broken != tc.broken || got.QueryFailed != tc.query || (!tc.lastData.IsZero() && !got.LastDataAt.Equal(tc.lastData)) {
				t.Errorf("得 %+v，要断 = %v、查不了 = %v、最新一条 %v", got, tc.broken, tc.query, tc.lastData)
			}
		})
	}
}

// 存储一直没就绪：以前来过数据的照旧写最后一条的时刻；不知道来没来过的说清楚这不是数据的时刻。查得了以后从头算
func TestObserve_NeverRead(t *testing.T) {
	down := func(time.Time) *cluster.ClusterSnapshot { return queriesFail(time.Time{}) }
	m := NewMemory()
	m.Observe("east", dataAt(t0, t0), t0)
	if got := play(m, t0.Add(30*time.Second), 8*time.Minute, down); !got.Broken || got.NeverRead || !got.LastDataAt.Equal(t0) {
		t.Errorf("以前来过数据的，得 %+v", got)
	}
	m = NewMemory()
	if got := play(m, t0, 4*time.Minute, down); got.Broken || !got.NeverRead {
		t.Errorf("还没满 %v 不算断，得 %+v", StaleAfter, got)
	}
	back := t0.Add(5 * time.Minute)
	m.Observe("east", dataAt(time.Time{}, time.Time{}), back)
	if got := play(m, back.Add(30*time.Second), 4*time.Minute, down); got.Broken || !got.LastDataAt.Equal(back.Add(30*time.Second)) {
		t.Errorf("中间查得了一次，之后重新算起，得 %+v", got)
	}
}

// 结论从什么时候起成立：变了重新算；中间没收到快照的也重新算（那一段不知道断没断）
func TestObserve_Since(t *testing.T) {
	stopped := func(time.Time) *cluster.ClusterSnapshot { return dataAt(t0, t0) }
	m := NewMemory()
	if got := play(m, t0, 9*time.Minute, stopped); !got.Since.Equal(t0.Add(5*time.Minute + 30*time.Second)) {
		t.Errorf("断是从第 5 分 30 秒起认的，得 %v", got.Since)
	}
	back := t0.Add(40 * time.Minute) // Agent 不在半小时，回来时采集器还停着
	if got := m.Observe("east", stopped(back), back); !got.Broken || !got.Since.Equal(back) {
		t.Errorf("Agent 回来之后重新算起，得 %+v", got)
	}
	if got := m.Observe("east", withOTel(nil), back.Add(30*time.Second)); !got.Broken || !got.LastDataAt.Equal(t0) {
		t.Errorf("这一份没带遥测：沿用以前知道的，得 %+v", got)
	}
	if got := m.Observe("east", dataAt(back.Add(50*time.Second), t0), back.Add(time.Minute)); got.Broken || !got.Since.Equal(back.Add(time.Minute)) {
		t.Errorf("数据回来了，得 %+v", got)
	}
	if s, ok := m.Current("east"); !ok || !s.Fresh(back.Add(2*time.Minute)) || s.Fresh(back.Add(time.Hour)) {
		t.Errorf("一小时没有新快照的判断不作数，得 %+v", s)
	}
	if s := (*Memory)(nil).Observe("east", stopped(back), back); s.Broken {
		t.Error("没接上时一律没断")
	}
}
