package core

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// targetSnap 一个 K8s 命名空间里的工作负载 gateway（一个正常的 Pod、K8s Service gateway 选中它），链路里两行：
// 健康的 shop/gateway@dev，与按 mode 变的失败的一行（1000 次请求全失败；低流量的是 10 次）。返回快照、应开事件的主体、
// 应在图上且风险为 0 的健康对照（没有时为空）
func targetSnap(mode string, at time.Time) (*cluster.ClusterSnapshot, string, string) {
	snap := &cluster.ClusterSnapshot{ClusterID: mergeCluster, FetchedAt: at, OTel: &cluster.OTelSnapshot{}}
	place := func(k8sNs string) {
		b := mergeSnap("")
		s, d, rs, p := b.Services[0], b.Deployments[0], b.ReplicaSets[0], b.Pods[0]
		s.Summary.Namespace, d.Summary.Namespace, rs.Namespace, p.Summary.Namespace = k8sNs, k8sNs, k8sNs, k8sNs
		p.Containers = []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: true}}
		p.Summary.NodeName = ""
		snap.Deployments = append(snap.Deployments, d)
		snap.ReplicaSets = append(snap.ReplicaSets, rs)
		snap.Pods = append(snap.Pods, p)
		snap.Services = append(snap.Services, s)
	}
	good := apm.APMService{Namespace: "shop", Name: "gateway", Environment: "dev", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "gateway",
		SpanCount: 1000, SuccessRate: 1, RPS: 1, P99Ms: 20, LatestSpanUnixNano: at.UnixNano()}
	bad := good
	bad.Environment, bad.SuccessRate, bad.ErrorCount, bad.K8sNamespace = "prod", 0, 1000, "shop-prod"
	switch {
	case mode == "noK8s":
	case strings.HasPrefix(mode, "twoEnvs"): // 两个环境的行落在同一个工作负载上（同一个 K8s Service）
		place("shop")
		bad.K8sNamespace = "shop"
	case mode == "logicalNamespace": // 服务命名空间 shop，两个环境各落在自己的 K8s 命名空间
		place("ops-dev")
		place("ops-prod")
		good.K8sNamespace, bad.K8sNamespace = "ops-dev", "ops-prod"
	case mode == "otherWorkload": // 失败的那行标的是另一个工作负载（名下没有 Pod）：落点认不准，不并
		place("shop")
		bad.K8sNamespace, bad.WorkloadName = "shop", "other"
		other := snap.Deployments[0]
		other.Summary.Name, other.Summary.Replicas = "other", 0
		snap.Deployments = append(snap.Deployments, other)
	case strings.HasPrefix(mode, "oldName"): // 同一个环境、同一个工作负载在链路里还有一个旧名字
		place("shop")
		bad.Environment, bad.K8sNamespace, bad.Name = good.Environment, "shop", "gateway-old"
		if mode == "oldNameOffsite" { // 服务命名空间 app 与 K8s 命名空间 shop 不同
			good.Namespace, bad.Namespace = "app", "app"
		}
	default: // 两个环境各落在自己的 K8s 命名空间（各有 K8s Service）
		place("shop")
		place("shop-prod")
	}
	if strings.HasSuffix(mode, "Frozen") {
		bad.LatestSpanUnixNano = 1 // 最新的请求时刻一直不动：每轮读到的是同一批请求
	}
	if strings.HasSuffix(mode, "LowTraffic") || mode == "oldNameNewFailure" {
		bad.SpanCount, bad.ErrorCount, bad.RPS = 10, 10, 10.0/900
	}
	snap.OTel.APMServices = []apm.APMService{good, bad}
	if strings.HasSuffix(mode, "Reversed") {
		slices.Reverse(snap.OTel.APMServices)
	}
	if mode == "twoEnvsWithCall" {
		snap.OTel.APMTopology = &apm.Topology{
			Nodes: []apm.TopologyNode{{Id: "shop/client@prod", Name: "client", Namespace: "shop", Environment: "prod", Type: "service"}, {Id: "shop/gateway@prod", Name: "gateway", Namespace: "shop", Environment: "prod", Type: "service"}},
			Edges: []apm.TopologyEdge{{Source: "shop/client@prod", Target: "shop/gateway@prod", CallCount: 1000}},
		}
	}
	subject := aiops.ServiceKey(bad.Namespace, bad.Name, bad.Environment)
	peer := aiops.ServiceKey(good.Namespace, good.Name, good.Environment)
	if bad.Name != good.Name { // 旧名字的失败记在主名上
		subject, peer = peer, ""
	}
	return snap, subject, peer
}

// targetRun 每 10 秒一轮、经 JSON 编解码与 Processor（标同一批请求、新的失败）送进引擎
type targetRun struct {
	*mergeEngine
	start time.Time
	proc  processor.SnapshotProcessor
}

func newTargetRun(t *testing.T) *targetRun {
	m := newMergeEngine(t)
	start := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	m.clock = start
	m.engine.now = func() time.Time { return m.clock }
	m.scorer.SetClock(m.engine.now)
	return &targetRun{mergeEngine: m, start: start, proc: processor.NewProcessor(processor.Config{Store: m.store, Now: m.engine.now, OnSnapshotReceived: m.OnSnapshot})}
}

func (r *targetRun) feed(t *testing.T, i int, snap *cluster.ClusterSnapshot) {
	t.Helper()
	snap.AgentRunID, snap.SnapshotSeq = "agent", uint64(i)
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var wire cluster.ClusterSnapshot
	if err = json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if err = r.proc.ProcessSnapshot(t.Context(), mergeCluster, &wire); err != nil {
		t.Fatal(err)
	}
	r.proc.WaitIdle()
}

// transitions 主体的开立、升级次数与用过的事件号
type transitions struct {
	opened, escalated int
	ids               map[string]bool
	others            []string // 别的主体开的事件
}

func (r *targetRun) watch(subject string, ignore ...string) *transitions {
	tr := &transitions{ids: map[string]bool{}}
	r.SubscribeTransitions(func(x aiops.IncidentTransition) {
		if x.SubjectKey != subject {
			if x.Kind == aiops.TransitionCreated && !slices.Contains(ignore, x.SubjectKey) {
				tr.others = append(tr.others, x.SubjectKey)
			}
			return
		}
		tr.ids[x.IncidentID] = true
		switch x.Kind {
		case aiops.TransitionCreated:
			tr.opened++
		case aiops.TransitionEscalated:
			tr.escalated++
		}
	})
	return tr
}

// 检测到的服务异常都评到一个实体上：同一个工作负载上的另一个环境、另一个名字出错时，开事件、升级与新证据的判断都照常；
// 认不准归属（另一个工作负载、各有 K8s Service）的保持各自的实体；健康的对照风险为 0
func TestServiceTargets_DetectedSignalsReachAnEntity(t *testing.T) {
	cases := []struct {
		mode              string
		opened, escalated int
	}{
		{"noK8s", 1, 1},
		{"split", 1, 1},
		{"splitReversed", 1, 1},
		{"logicalNamespace", 1, 1},
		{"otherWorkload", 1, 1},
		{"twoEnvs", 1, 1},
		{"twoEnvsReversed", 1, 1},
		{"twoEnvsWithCall", 1, 1},
		{"twoEnvsFrozen", 0, 0},
		{"twoEnvsLowTraffic", 1, 0},
		{"oldName", 1, 1},
		{"oldNameReversed", 1, 1},
		{"oldNameOffsite", 1, 1},
		{"oldNameFrozen", 0, 0},
		{"oldNameLowTraffic", 1, 0},
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			r := newTargetRun(t)
			_, subject, peer := targetSnap(c.mode, r.start)
			tr := r.watch(subject, "shop/service/client@prod")
			var signals, scored, positive, peerZero int
			for i := 1; i <= 90; i++ {
				r.clock = r.start.Add(time.Duration(i) * 10 * time.Second)
				snap, _, _ := targetSnap(c.mode, r.clock)
				r.feed(t, i, snap)
				for _, a := range r.anomalyCache[mergeCluster] {
					if a.IsAnomaly && a.MetricName == aiops.MetricAPMHighErrorRate {
						signals++
					}
				}
				if v := r.scorer.GetEntityRisk(mergeCluster, subject); v != nil {
					scored++
					if v.RFinal > 0 {
						positive++
					}
				}
				if v := r.scorer.GetEntityRisk(mergeCluster, peer); peer != "" && v != nil && v.RFinal == 0 {
					peerZero++
				}
			}
			if signals != 90 || scored != 90 || positive != 90 {
				t.Errorf("信号 %d 轮、评到 %d 轮、风险为正 %d 轮，want 都是 90", signals, scored, positive)
			}
			if peer != "" && peerZero != 90 {
				t.Errorf("健康的 %s 在图上且风险为 0 的轮数 %d，want 90", peer, peerZero)
			}
			if tr.opened != c.opened || tr.escalated != c.escalated || len(tr.ids) > 1 || len(tr.others) != 0 {
				t.Errorf("开立 %d、升级 %d、事件号 %d 个、别的主体 %v；want 开立 %d、升级 %d、一个事件号、没有别的主体",
					tr.opened, tr.escalated, len(tr.ids), tr.others, c.opened, c.escalated)
			}
		})
	}
}

// 两个环境各有 K8s Service 时选中关系照旧各归各的（服务命名空间与 K8s 命名空间不同也一样）
func TestServiceTargets_SelectsStayWithTheirEnvironment(t *testing.T) {
	for _, mode := range []string{"split", "splitReversed", "logicalNamespace"} {
		r := newTargetRun(t)
		r.clock = r.start.Add(10 * time.Second)
		snap, prod, dev := targetSnap(mode, r.clock)
		r.feed(t, 1, snap)
		d, p := "shop", "shop-prod"
		if mode == "logicalNamespace" {
			d, p = "ops-dev", "ops-prod"
		}
		g := r.GetGraph(mergeCluster)
		if !hasEdge(g, prod, p+"/pod/gateway-7d-a", "selects") || !hasEdge(g, dev, d+"/pod/gateway-7d-a", "selects") ||
			hasEdge(g, prod, d+"/pod/gateway-7d-a", "selects") || hasEdge(g, dev, p+"/pod/gateway-7d-a", "selects") {
			t.Errorf("%s: 选中关系按环境各归各的", mode)
		}
	}
}

// 低流量旧名字一直是那 10 次失败：只开立不升级；第 49 轮起多了一次新的失败才升级
func TestServiceTargets_LowTrafficOldNameNeedsNewFailure(t *testing.T) {
	r := newTargetRun(t)
	_, subject, _ := targetSnap("oldNameNewFailure", r.start)
	tr := r.watch(subject)
	for i := 1; i <= 90; i++ {
		if i == 49 && (tr.opened != 1 || tr.escalated != 0) {
			t.Fatalf("新的失败之前：开立 %d、升级 %d，want 1、0", tr.opened, tr.escalated)
		}
		r.clock = r.start.Add(time.Duration(i) * 10 * time.Second)
		snap, _, _ := targetSnap("oldNameNewFailure", r.clock)
		if i >= 49 {
			old := &snap.OTel.APMServices[1]
			old.SpanCount, old.ErrorCount, old.RPS = 11, 11, 11.0/900
		}
		r.feed(t, i, snap)
	}
	if tr.opened != 1 || tr.escalated != 1 || len(tr.ids) != 1 {
		t.Errorf("开立 %d、升级 %d、事件号 %d 个，want 1、1、1", tr.opened, tr.escalated, len(tr.ids))
	}
}

// 旧名字与主名的请求有的是新的、有的是同一批：按各自读自的那一行判，旧读数的高分不盖住另一个名字的新失败
func TestServiceTargets_FreshnessPerName(t *testing.T) {
	cases := []struct {
		name               string
		mainFails          bool
		mainNew, oldNew    bool
		reversed, wantOpen bool
	}{
		{name: "旧名字有新的失败、主名健康但没新请求", mainNew: false, oldNew: true, wantOpen: true},
		{name: "旧名字的失败是同一批、主名健康有新请求", mainNew: true, oldNew: false, wantOpen: false},
		{name: "两个名字都在失败：主名是同一批、旧名字是新的", mainFails: true, mainNew: false, oldNew: true, wantOpen: true},
		{name: "同上，清单倒序", mainFails: true, mainNew: false, oldNew: true, reversed: true, wantOpen: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newTargetRun(t)
			_, subject, _ := targetSnap("oldName", r.start)
			tr := r.watch(subject)
			for i := 1; i <= 90; i++ {
				r.clock = r.start.Add(time.Duration(i) * 10 * time.Second)
				snap, _, _ := targetSnap("oldName", r.clock)
				rows := snap.OTel.APMServices
				if c.mainFails {
					rows[0].SuccessRate, rows[0].ErrorCount = 0, 1000
				}
				if !c.mainNew {
					rows[0].LatestSpanUnixNano = r.start.UnixNano()
				}
				if !c.oldNew {
					rows[1].LatestSpanUnixNano = r.start.UnixNano()
				}
				if c.reversed {
					slices.Reverse(rows)
				}
				r.feed(t, i, snap)
			}
			if got := tr.opened == 1 && tr.escalated == 1; got != c.wantOpen || (!c.wantOpen && tr.opened != 0) {
				t.Errorf("开立 %d、升级 %d，want 开立并升级 = %v", tr.opened, tr.escalated, c.wantOpen)
			}
		})
	}
}

// 调用边的端点与信号用同一个对应：一直没有边、前 40 轮有边、后 50 轮才有边，都只在主名上开一起；
// 图上没有旧名字的实体与边，调用方经主名受传播影响；给模型的异常说明写着读自哪个服务
func TestServiceTargets_CallsFollowTheSameTarget(t *testing.T) {
	const old = "shop/service/gateway-old@dev"
	const client = "shop/service/client@dev"
	for _, window := range []string{"never", "first40", "last50"} {
		t.Run(window, func(t *testing.T) {
			r := newTargetRun(t)
			_, subject, _ := targetSnap("oldName", r.start)
			tr := r.watch(subject, client)
			var traceable, oldNodes, oldCalls, calls, clientPositive int
			for i := 1; i <= 90; i++ {
				r.clock = r.start.Add(time.Duration(i) * 10 * time.Second)
				snap, _, _ := targetSnap("oldName", r.clock)
				if (window == "first40" && i <= 40) || (window == "last50" && i > 40) {
					snap.OTel.APMTopology = &apm.Topology{
						Nodes: []apm.TopologyNode{{Id: "shop/client@dev", Name: "client", Namespace: "shop", Environment: "dev", Type: "service"}, {Id: "shop/gateway-old@dev", Name: "gateway-old", Namespace: "shop", Environment: "dev", Type: "service"}},
						Edges: []apm.TopologyEdge{{Source: "shop/client@dev", Target: "shop/gateway-old@dev", CallCount: 1000}},
					}
				}
				r.feed(t, i, snap)
				if i <= 40 {
					continue
				}
				g := r.GetGraph(mergeCluster)
				if g.Nodes[old] != nil {
					oldNodes++
				}
				if hasEdge(g, client, old, "calls") {
					oldCalls++
				}
				if hasEdge(g, client, subject, "calls") {
					calls++
				}
				if v := r.scorer.GetEntityRisk(mergeCluster, client); v != nil && v.RFinal > 0 {
					clientPositive++
				}
				for _, a := range r.anomalyCache[mergeCluster] {
					if a.IsAnomaly && a.EntityKey == subject && a.MetricName == aiops.MetricAPMHighErrorRate && a.SourceKey == old &&
						strings.Contains(aiops.DescribeAnomalyForModel(a), old) && strings.Contains(aiops.DescribeAnomaly(a), old) {
						traceable++
					}
				}
			}
			want := 50
			if window == "never" {
				want = 0
			}
			if tr.opened != 1 || len(tr.ids) != 1 || len(tr.others) != 0 {
				t.Errorf("开立 %d、事件号 %d 个、别的主体 %v；want 只在主名上开一起", tr.opened, len(tr.ids), tr.others)
			}
			if traceable != 50 || oldNodes != 0 || oldCalls != 0 || calls != want || clientPositive != want {
				t.Errorf("后 50 轮：写明读自旧名 %d、旧名实体 %d、旧名的边 %d、主名的边 %d、调用方风险为正 %d；want 50、0、0、%d、%d",
					traceable, oldNodes, oldCalls, calls, clientPositive, want, want)
			}
		})
	}
}

// 只有一个环境、一个名字的服务：不换任何实体，开立与升级的时刻与改动之前相同（期望值是在改动之前的代码上跑出来的）
func TestServiceTargets_SingleNameUnchanged(t *testing.T) {
	r := newTargetRun(t)
	const subject = "shop/service/gateway@dev"
	var openedAt, escalatedAt time.Duration
	r.SubscribeTransitions(func(x aiops.IncidentTransition) {
		if x.SubjectKey != subject {
			return
		}
		switch x.Kind {
		case aiops.TransitionCreated:
			openedAt = r.clock.Sub(r.start)
		case aiops.TransitionEscalated:
			escalatedAt = r.clock.Sub(r.start)
		}
	})
	var risks []float64
	for i := 1; i <= 60; i++ {
		r.clock = r.start.Add(time.Duration(i) * 10 * time.Second)
		snap, _, _ := targetSnap("oldName", r.clock)
		row := snap.OTel.APMServices[0]
		row.SuccessRate, row.ErrorCount = 0, 1000
		snap.OTel.APMServices = []apm.APMService{row}
		r.feed(t, i, snap)
		if v := r.scorer.GetEntityRisk(mergeCluster, subject); v != nil {
			risks = append(risks, v.RFinal)
		}
	}
	if openedAt != 2*time.Minute+10*time.Second || escalatedAt != 7*time.Minute+20*time.Second {
		t.Errorf("开立于 %s、升级于 %s，want 2m10s、7m20s", openedAt, escalatedAt)
	}
	if len(risks) != 60 || risks[0] != singleNameFirstRisk || risks[59] != singleNameLastRisk {
		t.Errorf("风险：%d 轮，第一轮 %v、最后一轮 %v；want 60 轮、%v、%v", len(risks), first(risks), last(risks), singleNameFirstRisk, singleNameLastRisk)
	}
}

// 改动之前的代码上同一组输入的第一轮与第 60 轮的风险
const (
	singleNameFirstRisk = 0.4654999999999999
	singleNameLastRisk  = 0.814319765553801
)

func first(v []float64) float64 {
	if len(v) == 0 {
		return -1
	}
	return v[0]
}

func last(v []float64) float64 {
	if len(v) == 0 {
		return -1
	}
	return v[len(v)-1]
}

// 改动之前已在旧名字自己的键上开着的事件：旧名字能并到主名之后，那起事件照旧在原来的键上走（事件号不变），
// 主名上不另开一起；它结束之后旧名字的信号才记到主名上
func TestServiceTargets_OpenIncidentOnOldNameKeepsItsKey(t *testing.T) {
	r := newTargetRun(t)
	const old = "shop/service/gateway-old@dev"
	const main = "shop/service/gateway@dev"
	ids := map[string][]string{}
	recovering := false
	r.SubscribeTransitions(func(x aiops.IncidentTransition) {
		if x.Kind == aiops.TransitionCreated {
			ids[x.SubjectKey] = append(ids[x.SubjectKey], x.IncidentID)
		}
		if x.Kind == aiops.TransitionRecoveryStarted && x.SubjectKey == old {
			recovering = true
		}
	})
	round := func(i int, k8s, failing bool) {
		r.clock = r.start.Add(time.Duration(i) * 10 * time.Second)
		snap, _, _ := targetSnap("oldName", r.clock)
		if !k8s { // K8s Service 还没采到：两个名字各成一个实体（改动之前旧名字自己开事件的情形）
			snap.Services = nil
		}
		if !failing {
			snap.OTel.APMServices[1].SuccessRate, snap.OTel.APMServices[1].ErrorCount = 1, 0
		}
		r.feed(t, i, snap)
	}
	i := 1
	for ; i <= 30; i++ {
		round(i, false, true)
	}
	if len(ids[old]) != 1 || r.sm.OpenIncidentOf(mergeCluster, old) == "" {
		t.Fatalf("前 30 轮旧名字上开着一起：%v", ids)
	}
	held := ids[old][0]
	for ; i <= 60; i++ {
		round(i, true, true)
		if got := r.sm.OpenIncidentOf(mergeCluster, old); got != held {
			t.Fatalf("第 %d 轮：旧名字上的事件 %q，want 仍是 %s", i, got, held)
		}
	}
	if len(ids[main]) != 0 || len(ids[old]) != 1 {
		t.Fatalf("旧名字的事件没结束时主名上不另开：%v", ids)
	}
	if g := r.GetGraph(mergeCluster); g.Nodes[old] == nil {
		t.Fatal("旧名字的事件没结束时它的实体还在")
	}
	for end := i + 200; !recovering && i <= end; i++ { // 旧名字健康：进恢复观察（仍算没结束，照旧在原来的键上）
		round(i, true, false)
	}
	if got := r.sm.OpenIncidentOf(mergeCluster, old); !recovering || got != held || len(ids[main]) != 0 {
		t.Fatalf("恢复观察中（%v）仍在原来的键上：%q，主名上 %v", recovering, got, ids[main])
	}
	r.start = r.start.Add(aiops.ObservationEscalated + time.Hour) // 观察期满（引擎里每 10 分钟查一次）
	round(i, true, false)
	i++
	r.sm.CheckRecoveryToStable(t.Context())
	if r.sm.OpenIncidentOf(mergeCluster, old) != "" {
		t.Fatal("旧名字健康之后那起事件应能结束")
	}
	for end := i + 30; i <= end; i++ {
		round(i, true, true)
	}
	if len(ids[main]) != 1 || len(ids[old]) != 1 {
		t.Errorf("结束之后旧名字再出错记到主名上：%v", ids)
	}
}

// 只换服务的两类确定性信号；换成新的一条（原来那条不改），别的指标、不在表里的键原样
func TestRouteServiceSignals_OnlyServiceThresholdSignals(t *testing.T) {
	const old, main = "shop/service/gateway-old@dev", "shop/service/gateway@dev"
	targets := map[string]string{old: main}
	errRate := &aiops.AnomalyResult{EntityKey: old, MetricName: aiops.MetricAPMHighErrorRate, Detail: "错误率 100.0%", IsAnomaly: true}
	p99 := &aiops.AnomalyResult{EntityKey: old, MetricName: aiops.MetricAPMHighP99Latency, IsAnomaly: true}
	ema := &aiops.AnomalyResult{EntityKey: old, MetricName: "apm_error_rate", IsAnomaly: true}
	other := &aiops.AnomalyResult{EntityKey: "shop/service/checkout@dev", MetricName: aiops.MetricAPMHighErrorRate, IsAnomaly: true}
	signals := []*aiops.AnomalyResult{errRate, p99, ema, other}
	if n := routeServiceSignals(targets, signals); n != 2 {
		t.Fatalf("换了 %d 条，want 2", n)
	}
	for i, want := range []string{main, main, old, "shop/service/checkout@dev"} {
		if signals[i].EntityKey != want {
			t.Errorf("第 %d 条记到 %s，want %s", i, signals[i].EntityKey, want)
		}
	}
	if signals[0].SourceKey != old || signals[0].ReadingKey() != old || signals[0].Detail != "错误率 100.0%" {
		t.Errorf("换过的带原来的服务键、原文不变：%+v", signals[0])
	}
	if errRate.EntityKey != old || errRate.SourceKey != "" || signals[2] != ema || signals[3] != other {
		t.Error("原来那条不改，不换的原样")
	}
}
