package correlator

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops/grouping"
)

// callerCalleeIncidents 被调方先出问题、调用方一分钟后也出问题的两起（按依赖路径，调用方的那起应归到被调方下面）
func callerCalleeIncidents(now time.Time) []grouping.Candidate {
	return []grouping.Candidate{
		{IncidentID: "inc-callee", SubjectKey: idleCallee, StartedAt: now.Add(-5 * time.Minute), Risk: 0.9, Members: []string{idleCallee}},
		{IncidentID: "inc-caller", SubjectKey: idleCaller, StartedAt: now.Add(-4 * time.Minute), Risk: 0.6, Members: []string{idleCaller}},
	}
}

// 一天没调用的边：调用方的事件不再归到被调方下面、链路追踪不再走到被调方；对照：59 分钟前调过时照旧
func TestCallsIdle_GroupingAndTraceSkipIdleEdge(t *testing.T) {
	for name, tc := range map[string]struct {
		ago    time.Duration
		linked bool
	}{"一天前": {24 * time.Hour, false}, "59 分钟前": {59 * time.Minute, true}} {
		c, clock := clockedCorrelator()
		c.Update("c1", callsGraph(true, nil))
		clock.at = idleEpoch.Add(tc.ago)
		c.Update("c1", callsGraph(false, nil))
		g := c.GetGraph("c1")
		links := grouping.Group(callerCalleeIncidents(clock.at), g)
		if got := links["inc-caller"].RootIncidentID == "inc-callee"; got != tc.linked {
			t.Errorf("%s：调用方归到被调方下面 = %v，want %v（%+v）", name, got, tc.linked, links)
		}
		reached := false
		for _, n := range c.Trace("c1", idleCaller, "downstream", 3).Nodes {
			reached = reached || n.Key == idleCallee
		}
		if reached != tc.linked {
			t.Errorf("%s：链路追踪走到被调方 = %v，want %v", name, reached, tc.linked)
		}
	}
}

// 上游沿用旧拓扑重报（边在新图里、没有注入）：标了最近没调用的边也不进邻接表，不归组
func TestCallsIdle_StaleReportNotWalked(t *testing.T) {
	c, clock := clockedCorrelator()
	c.Update("c1", callsGraph(true, nil))
	at := idleEpoch
	clock.at = idleEpoch.Add(2 * time.Hour)
	g := callsGraph(true, &at)
	c.Update("c1", g)
	if e := callsEdge(t, g); !e.Idle {
		t.Fatal("边应标最近没调用")
	}
	if len(g.Adjacency()[idleCaller]) != 0 || len(g.Reverse()[idleCallee]) != 0 {
		t.Fatalf("邻接表里还有最近没调用的边：%v / %v", g.Adjacency()[idleCaller], g.Reverse()[idleCallee])
	}
	if links := grouping.Group(callerCalleeIncidents(clock.at), g); len(links) != 0 {
		t.Fatalf("不该归组：%+v", links)
	}
}
