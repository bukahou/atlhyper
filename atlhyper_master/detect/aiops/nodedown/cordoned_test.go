package nodedown

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

func cordoned(n cluster.Node) cluster.Node {
	n.Spec.Unschedulable = true
	return n
}

// 记的是不就绪那一刻封没封锁：之后解封、之后才封锁，都不改这一段；下一段另外看
func TestTracker_CordonedWhenItWentDown(t *testing.T) {
	down, back := t0.Add(5*time.Minute), t0.Add(9*time.Minute)
	reboot := []aiops.NodeReboot{{ClusterID: "c1", Node: "n1", At: back}}
	type step struct {
		at      time.Duration
		node    cluster.Node
		reboots []aiops.NodeReboot
	}
	up, lost := node("n1", "True", t0.Add(-time.Hour)), node("n1", "Unknown", down)
	for _, tc := range []struct {
		name  string
		steps []step
		want  bool
	}{
		{"先封锁，后不就绪", []step{{0, cordoned(up), nil}, {5*time.Minute + 5*time.Second, cordoned(lost), nil}}, true},
		{"没封锁", []step{{0, up, nil}, {5*time.Minute + 5*time.Second, lost, nil}}, false},
		{"不就绪之后才封锁", []step{{0, up, nil}, {5*time.Minute + 5*time.Second, lost, nil}, {6 * time.Minute, cordoned(lost), nil}}, false},
		{"回来之后解封，余波里还记得", []step{{0, cordoned(up), nil}, {5*time.Minute + 5*time.Second, cordoned(lost), nil}, {10 * time.Minute, node("n1", "True", back), nil}}, true},
		{"半小时前就解封了", []step{{-25 * time.Minute, cordoned(up), nil}, {0, up, nil}, {5*time.Minute + 5*time.Second, lost, nil}}, false},
		{"封锁着重启，快得没来得及标成不就绪", []step{{8*time.Minute + 50*time.Second, cordoned(up), nil}, {9*time.Minute + 10*time.Second, up, reboot}}, true},
		{"没封锁就重启", []step{{8*time.Minute + 50*time.Second, up, nil}, {9*time.Minute + 10*time.Second, up, reboot}}, false},
		{"回来又断，这一次没封锁", []step{{0, cordoned(up), nil}, {5*time.Minute + 5*time.Second, cordoned(lost), nil}, {9*time.Minute + 5*time.Second, node("n1", "True", back), nil},
			{12 * time.Minute, node("n1", "Unknown", t0.Add(11*time.Minute+50*time.Second)), nil}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := NewTracker()
			for _, s := range tc.steps {
				tr.Observe("c1", snapOf(s.node), s.reboots, t0.Add(s.at))
			}
			ep, ok := tr.Current("c1", "n1")
			if !ok || ep.Cordoned != tc.want {
				t.Errorf("正在算的一段 %+v（有没有：%v），封锁着不就绪应为 %v", ep, ok, tc.want)
			}
		})
	}
	if _, ok := NewTracker().Current("c1", "n1"); ok {
		t.Error("没有正在算的一段")
	}
}
