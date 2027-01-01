package atlhyper_master_v2

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// platformWorld 一个集群的底层此刻的样子；键 → 从什么时候坏的。Agent 每 30 秒查一轮，这里按时刻算出它数到第几轮
type platformWorld struct {
	from     string
	nodes    []string
	started  time.Time
	podsDown map[string]time.Time // 这台上的 Pod 从 Agent 那台连不上
	etcdDown map[string]time.Time // 这台的 API server 说 etcd 没过
	dnsDown  map[string]time.Time // 这台上的 DNS Pod 不答
	diskSlow map[string]time.Time // 这台的 sda 写入 7.8 秒
	drops    []metrics.DropReason // 各台最近丢的包（平时看过七天）；nil = 没有采集
	flushed  bool                 // 采集器采了刷写：diskSlow 那台慢的是刷写（一分钟只刷得成七次），写入平均看着照旧
}

func newPlatformWorld(from string, nodes ...string) *platformWorld {
	none := func() map[string]time.Time { return map[string]time.Time{} }
	return &platformWorld{from: from, nodes: nodes, started: time.Now(), podsDown: none(), etcdDown: none(), dnsDown: none(), diskSlow: none()}
}

// rounds 从坏的那一刻到最近一轮，数到第几轮、第一轮的时刻（各轮在 30 秒的整数倍上）
func rounds(broke, now time.Time) (int, *time.Time) {
	const every = cluster.PlatformCheckInterval
	first, last := broke.Truncate(every).Add(every), now.Truncate(every)
	if last.Before(first) {
		return 0, nil
	}
	return int(last.Sub(first)/every) + 1, &first
}

func (w *platformWorld) attach(snap *cluster.ClusterSnapshot, now time.Time) {
	c := &cluster.PlatformChecks{CheckedAt: now.Truncate(cluster.PlatformCheckInterval), StartedAt: w.started, FromNode: w.from}
	bad := func(broke map[string]time.Time, node string) (int, *time.Time) {
		if at, ok := broke[node]; ok {
			return rounds(at, now)
		}
		return 0, nil
	}
	endpoint := func(e cluster.EndpointCheck, broke map[string]time.Time, why string) cluster.EndpointCheck {
		e.OK, e.LatencyMs, e.LastOKAt = true, 4, &w.started
		if e.BadStreak, e.BadSince = bad(broke, e.Node); e.BadStreak > 0 {
			e.OK, e.LatencyMs, e.ErrorType = false, 2000, why
		}
		return e
	}
	for i, n := range w.nodes {
		r := cluster.NodeReach{Node: n, NodeKnown: true, NodeOK: true, PodsTried: 3, PodsOK: 3, LastOKAt: &w.started}
		if r.FailStreak, r.FailingSince = bad(w.podsDown, n); r.FailStreak > 0 {
			r.PodsOK = 0
		}
		c.Nodes = append(c.Nodes, r)
		if i < 3 {
			c.Etcd = append(c.Etcd, endpoint(cluster.EndpointCheck{Kind: cluster.EndpointAPIServer, Target: n, Node: n}, w.etcdDown, cluster.EndpointErrorBadAnswer))
		}
		if i < 2 {
			c.DNS = append(c.DNS, endpoint(cluster.EndpointCheck{Kind: cluster.EndpointDNSPod, Namespace: "kube-system", Target: fmt.Sprintf("coredns-rs0-%d", i), Node: n}, w.dnsDown, cluster.EndpointErrorTimeout))
		}
		disk := metrics.NodeDisk{Device: "/dev/sda2", WriteIOPS: 20, AwaitWriteMs: 0.4}
		if w.flushed {
			disk.Flush = &metrics.DiskFlush{AwaitMs: 0.4, PerMinute: 600}
		}
		if at, ok := w.diskSlow[n]; ok && !now.Before(at) {
			if w.flushed {
				disk.Flush = &metrics.DiskFlush{AwaitMs: 7798, PerMinute: 7}
			} else {
				disk.AwaitWriteMs = 7798
			}
		}
		snap.OTel.MetricsNodes = append(snap.OTel.MetricsNodes, metrics.NodeMetrics{NodeName: n, Timestamp: now.Truncate(30 * time.Second), Disks: []metrics.NodeDisk{disk}})
	}
	if w.drops != nil {
		snap.OTel.PacketDrops = &metrics.PacketDrops{CheckedAt: now, WindowSeconds: 600}
		for _, n := range w.nodes {
			snap.OTel.PacketDrops.Nodes = append(snap.OTel.PacketDrops.Nodes, metrics.NodeDrops{Node: n, Known: true, UsualWindows: 1000, Reasons: w.drops})
		}
	}
	snap.Platform = c
}

// platformRig 一个集群：七台节点（前三台是控制面）、一个 DNS 工作负载、几个应用
func platformRig(t *testing.T, from string) (*flowRig, *platformWorld, *flowCluster) {
	r := newFlowRig(t)
	nodes := []string{"cp-1", "cp-2", "cp-3", "edge-1", "edge-2", "edge-3", "edge-4"}
	w := newPlatformWorld(from, nodes...)
	c := &flowCluster{id: "east", run: "run-east", born: time.Now().Add(-24 * time.Hour), nodes: nodes, downNodes: map[string]time.Time{}, extra: w.attach, apps: []*flowApp{
		{ns: "shop", name: "checkout", node: "cp-2", replicas: 1},
		{ns: "shop", name: "cart", node: "edge-1", replicas: 1},
		{ns: "kube-system", name: "coredns", node: "cp-1", replicas: 1},
	}}
	r.clusters = []*flowCluster{c}
	r.run(18*time.Minute, 10*time.Second)
	return r, w, c
}

// unreachable 自带检测「从外面打不开」开一起并马上通知（与告警条件模块交给引擎的一样）
func (r *flowRig) unreachable(subject, host string) {
	now := time.Now()
	member := &aiops.EntityRisk{EntityKey: subject, EntityType: aiops.ExtractEntityType(subject), RLocal: 0.9, RFinal: 0.9, FirstAnomaly: now.Unix()}
	risk := &aiops.SubjectRisk{SubjectKey: subject, RFinal: 0.9, Lead: member, Members: []*aiops.EntityRisk{member}}
	tr := aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: incident.NewIncidentID(now), ClusterID: "east", SubjectKey: subject, RootCause: subject, FromState: aiops.StateHealthy, ToState: aiops.StateWarning,
		Severity: "critical", RFinal: 0.9, PeakRisk: 0.9, Occurrences24h: 1, At: now, EpisodeStartedAt: now.Add(-time.Minute), Members: []string{subject},
		Detector: &aiops.DetectorTrigger{Key: string(model.DetectorProbeUnreachable), Target: host, Value: 3}}
	r.engine.RecordExternalTransition(context.Background(), tr, risk)
	tr.Kind, tr.FromState, tr.ToState, tr.ReachedIncident = aiops.TransitionEscalated, aiops.StateWarning, aiops.StateIncident, true
	r.engine.RecordExternalTransition(context.Background(), tr, risk)
	r.settle()
}

// platformEvent 一次变化里要核对的几项
type platformEvent struct {
	at                      time.Time
	kind, subject, severity string
	transition              aiops.IncidentTransition
}

func (r *flowRig) transitions(kind aiops.TransitionKind) (out []platformEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.lines {
		if t, ok := l.detail.(aiops.IncidentTransition); ok && t.Kind == kind {
			out = append(out, platformEvent{l.at, string(t.Kind), t.SubjectKey, t.Severity, t})
		}
	}
	return out
}

// sent 发出去的通知（标题与正文），按先后
func (r *flowRig) sent() (out []flowLine) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.lines {
		if l.what == "notify" {
			out = append(out, l)
		}
	}
	return out
}

func (r *flowRig) subjectsOf(events []platformEvent) string {
	var out []string
	for _, e := range events {
		out = append(out, e.subject)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// story 每起事件的证据：信号、原因、原文
func (r *flowRig) evidence(incidentID string) string {
	r.t.Helper()
	detail, err := r.engine.GetIncidentDetail(r.t.Context(), incidentID)
	if err != nil || detail == nil {
		r.t.Fatalf("读事件 %s：%v", incidentID, err)
	}
	var lines []string
	for _, e := range detail.Evidence {
		lines = append(lines, e.Signal+" "+e.Reason+"："+e.Detail)
	}
	return strings.Join(lines, "\n")
}

func inSyncTest(t *testing.T, run func(t *testing.T)) {
	local := time.Local
	time.Local = time.UTC
	defer func() { time.Local = local }()
	synctest.Test(t, run)
}
