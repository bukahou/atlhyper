package nodedown

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model/cluster"
)

var t0 = time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

func node(name, ready string, since time.Time) cluster.Node {
	return cluster.Node{Summary: cluster.NodeSummary{Name: name, Ready: ready},
		Conditions: []cluster.NodeCondition{{Type: "Ready", Status: ready, LastTransitionTime: since}}}
}

func snapOf(nodes ...cluster.Node) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{Nodes: nodes}
}

// 现场看到不就绪：从 Ready 条件变化的时刻算起；回来后再算 3 分钟（状态机要持续 2 分钟才开事件），之后不算
func TestTracker_NotReadyThenBack(t *testing.T) {
	tr := NewTracker()
	down := t0.Add(90 * time.Second)
	got := tr.Observe("c1", snapOf(node("n1", "Unknown", down), node("n2", "True", t0.Add(-48*time.Hour))), nil, down.Add(3*time.Second))
	if len(got) != 1 || got[0].Node != "n1" || !got[0].Since.Equal(down) || !got[0].BackAt.IsZero() || got[0].Reason() != aiops.NodeDownNotReady {
		t.Fatalf("n1 不就绪、n2 正常：%+v", got)
	}
	back := t0.Add(176 * time.Second)
	got = tr.Observe("c1", snapOf(node("n1", "True", back), node("n2", "True", t0.Add(-48*time.Hour))), nil, back.Add(5*time.Second))
	if len(got) != 1 || !got[0].Since.Equal(down) || !got[0].BackAt.Equal(back) {
		t.Fatalf("回来后还算，起点不变：%+v", got)
	}
	if got := tr.Observe("c1", snapOf(node("n1", "True", back)), nil, back.Add(5*time.Second+3*time.Minute)); len(got) != 1 {
		t.Errorf("知道它回来之后 3 分钟之内还算：%+v", got)
	}
	if got := tr.Observe("c1", snapOf(node("n1", "True", back)), nil, back.Add(5*time.Second+3*time.Minute+time.Second)); len(got) != 0 {
		t.Errorf("回来超过 3 分钟不算：%+v", got)
	}
	end := back.Add(5*time.Second + 3*time.Minute + time.Second)
	if g := tr.ForGrouping("c1", end.Add(15*time.Minute)); len(g) != 1 || !g["n1"].Since.Equal(down) {
		t.Errorf("算完 15 分钟之内归组还认：%+v", g)
	}
	if g := tr.ForGrouping("c1", end.Add(15*time.Minute+time.Second)); len(g) != 0 {
		t.Errorf("之后不认：%+v", g)
	}
}

// 事后才知道重启（主控与节点一起重启）：只凭变更记录器比出来的重启也算一段；现场看到过不就绪的，重启接到那一段上
func TestTracker_Reboot(t *testing.T) {
	tr := NewTracker()
	back := t0.Add(176 * time.Second)
	rb := aiops.NodeReboot{ClusterID: "c1", Node: "n1", At: back, KernelFrom: "7.0.0-43", KernelTo: "7.0.0-44"}
	got := tr.Observe("c1", snapOf(node("n1", "True", back)), []aiops.NodeReboot{rb}, back.Add(30*time.Second))
	if len(got) != 1 || got[0].Reason() != aiops.NodeDownRebooted || !got[0].Since.Equal(back) || !got[0].BackAt.Equal(back) || got[0].Reboot == nil || got[0].Reboot.KernelTo != "7.0.0-44" {
		t.Fatalf("只有重启：%+v", got)
	}
	if got := tr.Observe("c1", snapOf(node("n1", "True", back)), []aiops.NodeReboot{rb}, back.Add(30*time.Second+3*time.Minute+time.Second)); len(got) != 0 {
		t.Errorf("知道重启后超过 3 分钟不算（同一次重启不会再开一段）：%+v", got)
	}
	if got := tr.Observe("c1", snapOf(node("n1", "True", back)), []aiops.NodeReboot{rb}, back.Add(10*time.Minute)); len(got) != 0 {
		t.Errorf("同一次重启再给进来也不再开：%+v", got)
	}

	// 主控晚起来：回来 8 分钟后才比出重启，从知道起再算 3 分钟；回来超过 15 分钟才比出来的只记变更
	late := NewTracker()
	if got := late.Observe("c1", snapOf(node("n1", "True", back)), []aiops.NodeReboot{rb}, back.Add(8*time.Minute)); len(got) != 1 {
		t.Errorf("晚比出来的重启也开一段：%+v", got)
	}
	if got := late.Observe("c1", snapOf(node("n1", "True", back)), []aiops.NodeReboot{rb}, back.Add(10*time.Minute)); len(got) != 1 {
		t.Errorf("从知道起算 3 分钟：%+v", got)
	}
	if got := NewTracker().Observe("c1", snapOf(node("n1", "True", back)), []aiops.NodeReboot{rb}, back.Add(16*time.Minute)); len(got) != 0 {
		t.Errorf("太晚比出来的不开：%+v", got)
	}

	tr2 := NewTracker()
	down := t0.Add(90 * time.Second)
	tr2.Observe("c1", snapOf(node("n1", "Unknown", down)), nil, down.Add(time.Second))
	got = tr2.Observe("c1", snapOf(node("n1", "True", back)), []aiops.NodeReboot{rb}, back.Add(10*time.Second))
	if len(got) != 1 || got[0].Reason() != aiops.NodeDownRebooted || !got[0].Since.Equal(down) || !got[0].BackAt.Equal(back) {
		t.Errorf("不就绪那一段接上重启：%+v", got)
	}
	if got := tr2.Observe("c2", snapOf(node("n1", "True", back)), nil, back.Add(10*time.Second)); len(got) != 0 {
		t.Errorf("集群各算各的：%+v", got)
	}
}

// 节点从快照里没了（删掉了）就不再算；Ready 条件的时刻缺了（零值）按这一轮算起
func TestTracker_NodeGoneAndMissingTransition(t *testing.T) {
	tr := NewTracker()
	now := t0.Add(time.Minute)
	got := tr.Observe("c1", snapOf(node("n1", "False", time.Time{})), nil, now)
	if len(got) != 1 || !got[0].Since.Equal(now) {
		t.Fatalf("没有变化时刻：%+v", got)
	}
	if got := tr.Observe("c1", snapOf(), nil, now.Add(time.Second)); len(got) != 0 {
		t.Errorf("节点没了：%+v", got)
	}
}

// 给证据与时间线的一句：不就绪、回来、重启（内核变没变）
func TestEpisode_Detail(t *testing.T) {
	back := t0.Add(time.Minute)
	cases := []struct {
		ep   Episode
		want string
	}{
		{Episode{Node: "n1", Since: t0}, "节点不就绪（Ready 条件不是 True）"},
		{Episode{Node: "n1", Since: t0, BackAt: back}, "节点不就绪后已回来（Ready 条件回到 True）"},
		{Episode{Node: "n1", Since: back, BackAt: back, Reboot: &aiops.NodeReboot{KernelFrom: "a", KernelTo: "b"}}, "节点重启过（内核 a → b）"},
		{Episode{Node: "n1", Since: back, BackAt: back, Reboot: &aiops.NodeReboot{KernelFrom: "a", KernelTo: "a"}}, "节点重启过（内核没变：a）"},
		{Episode{Node: "n1", Since: back, BackAt: back, Reboot: &aiops.NodeReboot{}}, "节点重启过"},
	}
	for _, c := range cases {
		if got := c.ep.Detail(); got != c.want {
			t.Errorf("%+v → %q，期望 %q", c.ep, got, c.want)
		}
	}
}
