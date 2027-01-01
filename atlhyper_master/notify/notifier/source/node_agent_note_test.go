package source

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/datagap/nodeagents"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model_v3/agent"
)

type fakeNodeAgents []nodeagents.Node

func (f fakeNodeAgents) Current(string, time.Time) []nodeagents.Node { return f }

type alertsByPrint map[string]*database.NotifyAlert

func (a alertsByPrint) Get(_ context.Context, fingerprint string) (*database.NotifyAlert, error) {
	return a[fingerprint], nil
}

// 断满十五分钟说一次，回来说一声断了多久；全断了合成一条；说不准的不动；一小时内又断的、关了这一项的不说
func TestDataNoteSource_NodeAgents(t *testing.T) {
	ago := func(m int) time.Time { return sourceNow.Add(-time.Duration(m) * time.Minute) }
	fine := func(name string) nodeagents.Node { return nodeagents.Node{Name: name, LastAt: sourceNow} }
	gone := func(name string, minutes int) nodeagents.Node {
		return nodeagents.Node{Name: name, GoneSince: ago(minutes), LastAt: ago(minutes + 1)}
	}
	unsure := func(name string) nodeagents.Node { return nodeagents.Node{Name: name, Unsure: true, LastAt: ago(40)} }
	firing := func(node string, minutes int) alertsByPrint {
		return alertsByPrint{alert.NodeAgentFingerprint("prod", node): {Status: string(alert.StatusFiring), StartsAt: ago(minutes)}}
	}
	for _, c := range []struct {
		name  string
		nodes fakeNodeAgents
		had   alertsByPrint
		off   bool
		want  string // 「节点（全部为 *） 状态 那一句里要有的」，几条用；隔开
	}{
		{name: "都在", nodes: fakeNodeAgents{fine("node-1"), fine("node-2")}},
		{name: "断了十分钟：换 Agent 也会断一会儿", nodes: fakeNodeAgents{fine("node-1"), gone("node-2", 10)}},
		{name: "断满十五分钟", nodes: fakeNodeAgents{fine("node-1"), gone("node-2", 15)}, want: "node-2 firing 监控断了 16 分钟"},
		{name: "说过了", nodes: fakeNodeAgents{fine("node-1"), gone("node-2", 60)}, had: firing("node-2", 61)},
		{name: "回来了", nodes: fakeNodeAgents{fine("node-1"), fine("node-2")}, had: firing("node-2", 120), want: "node-2 resolved 一共断了 2 小时"},
		{name: "说过之后节点没就绪了：不当它回来了", nodes: fakeNodeAgents{fine("node-1"), unsure("node-2")}, had: firing("node-2", 120)},
		{name: "全断了", nodes: fakeNodeAgents{gone("node-1", 15), gone("node-2", 16)}, want: "* firing 每一台的 CPU"},
		{name: "一台没就绪，别的全断了", nodes: fakeNodeAgents{unsure("node-1"), gone("node-2", 15), gone("node-3", 15)}, want: "* firing 每一台的 CPU"},
		{name: "只有一台节点的集群", nodes: fakeNodeAgents{gone("node-1", 15)}, want: "node-1 firing 监控断了"},
		{name: "全断之后只剩一台没回来", nodes: fakeNodeAgents{fine("node-1"), gone("node-2", 40)}, had: firing("", 41), want: "* resolved 一共断了 41 分钟；node-2 firing 监控断了 41 分钟"},
		{name: "半小时前刚说过、好了又断", nodes: fakeNodeAgents{fine("node-1"), gone("node-2", 15)}, had: alertsByPrint{alert.NodeAgentFingerprint("prod", "node-2"): {Status: string(alert.StatusResolved), StartsAt: ago(50)}}},
		{name: "这一项关着", nodes: fakeNodeAgents{fine("node-1"), gone("node-2", 15)}, off: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			submitted := &fakeSubmitter{}
			agents := &fakeAgents{agents: []agentmodel.AgentInfo{{ClusterID: "prod"}}}
			s := NewDataNoteSource(agents, nil, nil, c.had, submitted, DataNoteConfig{Now: func() time.Time { return sourceNow }, NodeAgents: c.nodes,
				Enabled: func() bool { return c.off }, NodeAgentEnabled: func() bool { return !c.off }}) // 与「监控数据断了」各有各的开关
			s.check()
			var got []string
			for _, a := range submitted.alerts {
				node := strings.TrimPrefix(a.Labels[alert.LabelSubject], "_cluster/node/")
				if node == "" {
					node = "*"
				}
				if a.Quiet || !a.ToldOnce() {
					t.Errorf("要说出来、只说一次：%+v", a)
				}
				got = append(got, node+" "+string(a.Status)+" "+a.Summary)
			}
			var want []string
			if c.want != "" {
				want = strings.Split(c.want, "；")
			}
			if len(got) != len(want) {
				t.Fatalf("得 %q，该 %q", got, want)
			}
			for i, w := range want {
				head, said, _ := strings.Cut(w, " ")
				status, said, _ := strings.Cut(said, " ")
				if !strings.HasPrefix(got[i], head+" "+status+" ") || !strings.Contains(got[i], said) {
					t.Errorf("得 %q，该 %q", got[i], w)
				}
			}
		})
	}
}
