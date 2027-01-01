package clockdiff

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// nodesPlay 每十秒一份快照放一小时；各台 kubelet 五分钟写一次心跳，用自己的钟（off 说这一刻快多少）；station 是写快照那台快多少
func nodesPlay(m *Memory, names []string, station time.Duration, off func(node string, passed time.Duration) time.Duration, every time.Duration) {
	beats := map[string]time.Time{}
	for passed := time.Duration(0); passed < time.Hour; passed += every {
		now := t0.Add(passed)
		snap := &cluster.ClusterSnapshot{FetchedAt: now.Add(station)}
		for i, name := range names {
			phase := time.Duration(i) * 70 * time.Second
			if beats[name].IsZero() || (passed+phase)%(5*time.Minute) < every {
				beats[name] = now.Add(-3 * time.Second).Add(off(name, passed))
			}
			snap.Nodes = append(snap.Nodes, cluster.Node{Summary: cluster.NodeSummary{Name: name}, Conditions: []cluster.NodeCondition{{Type: "Ready", Status: "True", LastHeartbeatTime: beats[name]}}})
		}
		m.Observe("east", snap.FetchedAt, now)
		m.observeNodes("east", snap, now)
	}
}

// 是哪一台、差几分钟、慢还是快：写快照的那台自己差着也说得对；三台以下与主控比；都对得上的、快照断断续续量不准的不说
func TestMemory_Nodes(t *testing.T) {
	only := func(node string, d time.Duration) func(string, time.Duration) time.Duration {
		return func(name string, _ time.Duration) time.Duration {
			if name == node {
				return d
			}
			return 0
		}
	}
	four, two := []string{"node-1", "node-2", "node-3", "node-4"}, []string{"node-1", "node-2"}
	for _, c := range []struct {
		name    string
		nodes   []string
		station time.Duration
		off     func(string, time.Duration) time.Duration
		every   time.Duration
		want    string // 「哪台 慢几分」；快的写负数
	}{
		{"都对得上", four, 0, only("", 0), 10 * time.Second, ""},
		{"一台慢四分钟", four, 0, only("node-3", -4*time.Minute), 10 * time.Second, "node-3 4"},
		{"一台快三分钟", four, 0, only("node-1", 3*time.Minute), 10 * time.Second, "node-1 -3"},
		{"差四十秒不算", four, 0, only("node-1", 40*time.Second), 10 * time.Second, ""},
		{"写快照的那台慢四分钟", four, -4 * time.Minute, only("node-2", -4*time.Minute), 10 * time.Second, "node-2 4"},
		{"两台里一台慢四分钟", two, 0, only("node-2", -4*time.Minute), 10 * time.Second, "node-2 4"},
		{"两台里写快照的那台慢四分钟", two, -4 * time.Minute, only("node-1", -4*time.Minute), 10 * time.Second, "node-1 4"},
		{"两台一起慢：整个集群的事", two, -4 * time.Minute, func(string, time.Duration) time.Duration { return -4 * time.Minute }, 10 * time.Second, ""},
		{"只有一台", []string{"node-1"}, 0, only("node-1", -4*time.Minute), 10 * time.Second, ""},
		{"走着走着慢了，又对好了", four, 0, func(name string, passed time.Duration) time.Duration {
			if name == "node-3" && passed > 10*time.Minute && passed < 30*time.Minute {
				return -4 * time.Minute
			}
			return 0
		}, 10 * time.Second, ""},
		{"两份快照隔两分钟：量不准", four, 0, only("node-3", -4*time.Minute), 2 * time.Minute, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := NewMemory()
			nodesPlay(m, c.nodes, c.station, c.off, c.every)
			var got []string
			for _, d := range m.Nodes("east") {
				if d.Off() {
					got = append(got, fmt.Sprintf("%s %.0f", d.Node, d.Behind.Minutes()))
				}
			}
			if s := strings.Join(got, "；"); s != c.want {
				t.Errorf("得 %q，该 %q", s, c.want)
			}
		})
	}
}
