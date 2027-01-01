package correlator

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/risk"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

const (
	idleCaller = "shop/service/gateway"
	idleCallee = "shop/service/checkout"
	idleSelf   = 0.6 // 评分器默认的自身权重
)

var idleEpoch = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// idleClock 依赖图管理器的假时钟
type idleClock struct{ at time.Time }

func (c *idleClock) now() time.Time { return c.at }

func clockedCorrelator() (*Correlator, *idleClock) {
	clock := &idleClock{at: idleEpoch}
	c := NewCorrelator()
	c.now = clock.now
	return c, clock
}

// callsGraph 两个服务；withCall 时带一条调用方 → 被调方的 calls 边（seenAt 非 nil 时按上游给的时刻记，即沿用的旧拓扑）
func callsGraph(withCall bool, seenAt *time.Time) *aiops.DependencyGraph {
	g := aiops.NewDependencyGraph("c1")
	g.AddNode(idleCaller, "service", "shop", "gateway", nil)
	g.AddNode(idleCallee, "service", "shop", "checkout", nil)
	if withCall {
		g.AddEdge(idleCaller, idleCallee, "calls", 1)
		g.Edges[0].LastSeen = seenAt
	}
	g.RebuildIndex()
	return g
}

func callsEdge(t *testing.T, g *aiops.DependencyGraph) *aiops.GraphEdge {
	t.Helper()
	for _, e := range g.Edges {
		if e.Type == "calls" && e.From == idleCaller && e.To == idleCallee {
			return e
		}
	}
	t.Fatal("图上没有这条调用边")
	return nil
}

// callerRisk 被调方满分、调用方自己没有异常时，调用方传播后的分
func callerRisk(g *aiops.DependencyGraph) float64 {
	final, _ := risk.Propagate(g, map[string]float64{idleCallee: 1.0}, idleSelf)
	return final[idleCaller]
}

// 24 小时前见到的调用：两端都还在，图上留着、标最近没调用，不再给调用方加分（原来仍加 0.4）
func TestCallsIdle_OldCallNoLongerPropagates(t *testing.T) {
	c, clock := clockedCorrelator()
	c.Update("c1", callsGraph(true, nil))
	clock.at = idleEpoch.Add(24 * time.Hour)
	g := callsGraph(false, nil)
	c.Update("c1", g)
	e := callsEdge(t, g)
	if !e.Idle || e.LastSeen == nil || !e.LastSeen.Equal(idleEpoch) {
		t.Fatalf("边：idle=%v lastSeen=%v", e.Idle, e.LastSeen)
	}
	if r := callerRisk(g); r != 0 {
		t.Fatalf("调用方的分 %v，want 0", r)
	}
}

// 对照：查询窗口之内（59 分钟前、正好 1 小时）见到的照常传；这一轮见到的照常传
func TestCallsIdle_WithinWindowPropagates(t *testing.T) {
	for name, ago := range map[string]time.Duration{"这一轮": 0, "59 分钟前": 59 * time.Minute, "正好 1 小时": time.Hour} {
		c, clock := clockedCorrelator()
		c.Update("c1", callsGraph(true, nil))
		clock.at = idleEpoch.Add(ago)
		g := callsGraph(ago == 0, nil)
		c.Update("c1", g)
		if e := callsEdge(t, g); e.Idle {
			t.Errorf("%s：不该标最近没调用", name)
		}
		if r := callerRisk(g); r < 0.399 || r > 0.401 {
			t.Errorf("%s：调用方的分 %v，want 0.4", name, r)
		}
	}
}

// 上游重报旧边（拓扑沿用上一份，同一条边、时刻没变）不续期：2 小时后照样最近没调用；重新真见到即恢复
func TestCallsIdle_StaleReportDoesNotRenew(t *testing.T) {
	c, clock := clockedCorrelator()
	c.Update("c1", callsGraph(true, nil))
	at := idleEpoch
	for step := 10 * time.Minute; clock.at.Before(idleEpoch.Add(2 * time.Hour)); {
		clock.at = clock.at.Add(step)
		c.Update("c1", callsGraph(true, &at))
	}
	g := c.GetGraph("c1")
	if e := callsEdge(t, g); !e.Idle || !e.LastSeen.Equal(idleEpoch) {
		t.Fatalf("重报旧边续期了：idle=%v lastSeen=%v", e.Idle, e.LastSeen)
	}
	if r := callerRisk(g); r != 0 {
		t.Fatalf("调用方的分 %v，want 0", r)
	}

	fresh := callsGraph(true, nil)
	c.Update("c1", fresh)
	if e := callsEdge(t, fresh); e.Idle || !e.LastSeen.Equal(clock.at) {
		t.Fatalf("重新见到没恢复：idle=%v lastSeen=%v", e.Idle, e.LastSeen)
	}
	if r := callerRisk(fresh); r < 0.399 {
		t.Fatalf("恢复后调用方的分 %v", r)
	}
	// 再来一份更旧的重报：不把时刻往前拉
	older := idleEpoch.Add(-time.Hour)
	stale := callsGraph(true, &older)
	c.Update("c1", stale)
	if e := callsEdge(t, stale); e.Idle || !e.LastSeen.Equal(clock.at) {
		t.Fatalf("旧的重报把时刻拉回去了：%v", e.LastSeen)
	}
}

// 一端已不在、过了查询窗口：照旧清掉（不留在图上）
func TestCallsIdle_GoneEndpointDropped(t *testing.T) {
	c, clock := clockedCorrelator()
	c.Update("c1", callsGraph(true, nil))
	clock.at = idleEpoch.Add(2 * time.Hour)
	g := aiops.NewDependencyGraph("c1")
	g.AddNode(idleCaller, "service", "shop", "gateway", nil)
	g.RebuildIndex()
	c.Update("c1", g)
	for _, e := range g.Edges {
		if e.Type == "calls" {
			t.Fatalf("一端不在了还留着：%+v", e)
		}
	}
}

// 拓扑是沿用上一份的：构建依赖图时 calls 边按那一份查到的时刻记；这一轮查到的不带（按现在记）
func TestBuildFromSnapshot_ReusedTopologyKeepsSeenAt(t *testing.T) {
	queried := idleEpoch.Add(-3 * time.Hour)
	otel := &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Name: "gateway", Namespace: "shop", SpanCount: 100}, {Name: "checkout", Namespace: "shop", SpanCount: 100}},
		APMTopology: &apm.Topology{
			Nodes: []apm.TopologyNode{{Id: apm.ServiceNodeID("shop", "gateway", ""), Name: "gateway", Namespace: "shop", Type: "service"},
				{Id: apm.ServiceNodeID("shop", "checkout", ""), Name: "checkout", Namespace: "shop", Type: "service"}},
			Edges: []apm.TopologyEdge{{Source: apm.ServiceNodeID("shop", "gateway", ""), Target: apm.ServiceNodeID("shop", "checkout", ""), CallCount: 10}},
		},
	}
	fresh := BuildFromSnapshot("c1", &cluster.ClusterSnapshot{}, otel, nil)
	if e := callsEdge(t, fresh); e.LastSeen != nil {
		t.Fatalf("这一轮查到的不该带时刻：%v", e.LastSeen)
	}
	otel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalTopology, LastSuccessAt: queried}}
	reused := BuildFromSnapshot("c1", &cluster.ClusterSnapshot{}, otel, nil)
	if e := callsEdge(t, reused); e.LastSeen == nil || !e.LastSeen.Equal(queried) {
		t.Fatalf("沿用的拓扑：%v，want %v", e.LastSeen, queried)
	}
}

// 存下的图恢复：带时刻的按存下的时刻判（3 小时前的照样最近没调用）；改版前存的（没有时刻）按恢复那一刻算，窗口过了才标
func TestCallsIdle_RestoredGraph(t *testing.T) {
	c, clock := clockedCorrelator()
	c.Update("c1", callsGraph(true, nil))
	clock.at = idleEpoch.Add(3 * time.Hour)
	c.Update("c1", callsGraph(false, nil))
	data, err := Serialize(c.GetGraph("c1"))
	if err != nil {
		t.Fatal(err)
	}

	restored, err := Deserialize(data)
	if err != nil {
		t.Fatal(err)
	}
	r, rclock := clockedCorrelator()
	rclock.at = idleEpoch.Add(4 * time.Hour)
	r.Update("c1", restored)
	if e := callsEdge(t, restored); !e.Idle || !e.LastSeen.Equal(idleEpoch) {
		t.Fatalf("恢复后：idle=%v lastSeen=%v", e.Idle, e.LastSeen)
	}

	legacy := callsGraph(true, nil) // 改版前存的：边上没有时刻
	l, lclock := clockedCorrelator()
	lclock.at = idleEpoch.Add(5 * time.Hour)
	l.Update("c1", legacy)
	if e := callsEdge(t, legacy); e.Idle || !e.LastSeen.Equal(lclock.at) {
		t.Fatalf("改版前存的：idle=%v lastSeen=%v", e.Idle, e.LastSeen)
	}
	lclock.at = lclock.at.Add(61 * time.Minute)
	next := callsGraph(false, nil)
	l.Update("c1", next)
	if e := callsEdge(t, next); !e.Idle {
		t.Fatal("恢复后一直没再见到，过了窗口要标最近没调用")
	}
}

// 图快照的指纹：最近没调用的变化算拓扑变了（只在跨过窗口时变）；最后见到的时刻每轮在变，不算
func TestFingerprint_IdleCountsLastSeenDoesNot(t *testing.T) {
	a, b := callsGraph(true, nil), callsGraph(true, nil)
	t1, t2 := idleEpoch, idleEpoch.Add(time.Minute)
	a.Edges[0].LastSeen, b.Edges[0].LastSeen = &t1, &t2
	if Fingerprint(a) != Fingerprint(b) {
		t.Fatal("只差最后见到的时刻，指纹不该变")
	}
	b.Edges[0].Idle = true
	if Fingerprint(a) == Fingerprint(b) {
		t.Fatal("标了最近没调用，指纹要变")
	}
}
