package nodeagents

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

var t0 = time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)

// shot 一份快照：四台节点，gone 里的没有读数
func shot(now time.Time, change func(snap *cluster.ClusterSnapshot), gone ...string) *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{FetchedAt: now, OTel: &cluster.OTelSnapshot{NodeAgentsInstalled: true, Freshness: &cluster.SignalFreshness{MetricsAt: now}}}
	off := map[string]bool{}
	for _, name := range gone {
		off[name] = true
	}
	for _, name := range []string{"node-1", "node-2", "node-3", "node-4"} {
		snap.Nodes = append(snap.Nodes, cluster.Node{Summary: cluster.NodeSummary{Name: name, Ready: "True"}, Info: cluster.NodeInfo{OperatingSystem: "linux"}})
		if !off[name] {
			snap.OTel.MetricsNodes = append(snap.OTel.MetricsNodes, metrics.NodeMetrics{NodeName: name})
		}
	}
	if change != nil {
		change(snap)
	}
	return snap
}

// 只有节点好着、监控数据在来、这台却没有读数的才算断；每一种说不准的都不算，也不当它回来了
func TestMemory(t *testing.T) {
	for _, c := range []struct {
		name         string
		change       func(snap *cluster.ClusterSnapshot)
		gone         []string
		every        time.Duration // 隔多久一份；0 = 十秒
		want         string        // node-2 这时候：gone / fine / unsure；空 = 整个不判
		wantFor      time.Duration
		stopWatching time.Duration
	}{
		{name: "都在", want: "fine"},
		{name: "node-2 断了", gone: []string{"node-2"}, want: "gone", wantFor: 20 * time.Minute},
		{name: "全断了", gone: []string{"node-1", "node-2", "node-3", "node-4"}, change: func(s *cluster.ClusterSnapshot) { s.OTel.NodeMetricsOverdue = true }, want: "gone", wantFor: 20 * time.Minute},
		{name: "节点指标没查到", gone: []string{"node-1", "node-2", "node-3", "node-4"}, want: "unsure"},
		{name: "这一路沿用上一份", gone: []string{"node-2"}, change: func(s *cluster.ClusterSnapshot) {
			s.OTel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalNodeMetrics}}
		}, want: "unsure"},
		{name: "监控数据整个断着", gone: []string{"node-2"}, change: func(s *cluster.ClusterSnapshot) { s.OTel.Freshness.MetricsAt = s.FetchedAt.Add(-10 * time.Minute) }, want: "unsure"},
		{name: "节点没就绪", gone: []string{"node-2"}, change: func(s *cluster.ClusterSnapshot) { s.Nodes[1].Summary.Ready = "Unknown" }, want: "unsure"},
		{name: "节点被封锁、在腾空", gone: []string{"node-2"}, change: func(s *cluster.ClusterSnapshot) { s.Nodes[1].Spec.Unschedulable = true }, want: "unsure"},
		{name: "按地址认得出", gone: []string{"node-2"}, change: func(s *cluster.ClusterSnapshot) {
			s.Nodes[1].Addresses.InternalIP = "192.0.2.12"
			s.OTel.MetricsNodes = append(s.OTel.MetricsNodes, metrics.NodeMetrics{NodeName: "192.0.2.12"})
		}, want: "fine"},
		{name: "Windows 节点没有 Agent", gone: []string{"node-2"}, change: func(s *cluster.ClusterSnapshot) { s.Nodes[1].Info.OperatingSystem = "windows" }},
		{name: "旧结构，没有这一层", gone: []string{"node-2"}, change: func(s *cluster.ClusterSnapshot) { s.OTel.NodeAgentsInstalled = false }},
		{name: "好一阵没有新快照", gone: []string{"node-2"}, stopWatching: 5 * time.Minute},
		{name: "快照五分钟才一份：中间没看见", gone: []string{"node-2"}, every: 5 * time.Minute, want: "unsure"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, now := NewMemory(), t0
			m.Observe("c1", shot(now, nil), now)
			every := max(c.every, 10*time.Second)
			for end := t0.Add(20 * time.Minute); now.Before(end); {
				now = now.Add(every)
				m.Observe("c1", shot(now, c.change, c.gone...), now)
			}
			got := ""
			for _, n := range m.Current("c1", now.Add(c.stopWatching)) {
				if n.Name != "node-2" {
					continue
				}
				switch {
				case n.Unsure:
					got = "unsure"
				case n.GoneSince.IsZero():
					got = "fine"
				default:
					got = "gone"
					if lasted := now.Sub(n.GoneSince); lasted < c.wantFor-time.Minute || lasted > c.wantFor || n.LastAt != t0 {
						t.Errorf("断了 %v，最后一次 %v", lasted, n.LastAt)
					}
				}
			}
			if got != c.want {
				t.Errorf("得 %q，该 %q", got, c.want)
			}
		})
	}
}

// Station 断过半小时、回来时节点的读数晚一分钟才到：从看得见的那一刻重新算，不当成断了半小时
func TestMemory_CountsOnlyWhatItSaw(t *testing.T) {
	m := NewMemory()
	m.Observe("c1", shot(t0, nil), t0)
	back := t0.Add(30 * time.Minute)
	for i := range 6 {
		now := back.Add(time.Duration(i) * 10 * time.Second)
		m.Observe("c1", shot(now, nil, "node-2"), now)
	}
	if n := m.Current("c1", back.Add(50 * time.Second))[1]; n.Name != "node-2" || n.GoneSince.IsZero() || n.GoneSince.Before(back) {
		t.Errorf("得 %+v", n)
	}
}
