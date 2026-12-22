package chain

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

var t0 = time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)

func member(ns, typ, name string) aiops.IncidentMember {
	return aiops.IncidentMember{EntityKey: aiops.EntityKey(ns, typ, name), EntityType: typ, Namespace: ns, Name: name}
}

func detailOf(root string, members ...aiops.IncidentMember) *aiops.IncidentDetail {
	resolved := t0.Add(6 * time.Hour) // 观察期满才关闭，比异常结束晚得多
	d := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateStable, StartedAt: t0, ResolvedAt: &resolved, DurationS: 20 * 60, RootCause: root}}
	d.Members = members
	return d
}

func snapWithSeries() *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{}}
	apm := cluster.APMServiceTimeSeries{ServiceName: "checkout", Namespace: "shop"}
	node := cluster.NodeMetricsTimeSeries{NodeName: "worker-1"}
	for i := -30; i <= 30; i++ {
		at := t0.Add(time.Duration(i) * time.Minute)
		apm.Points = append(apm.Points, cluster.APMTimePoint{Timestamp: at, P95Ms: 100 + float64(i)})
		node.Points = append(node.Points, cluster.NodeMetricsPoint{Timestamp: at, MemPct: 50})
	}
	snap.OTel.APMTimeSeries = []cluster.APMServiceTimeSeries{apm}
	snap.OTel.NodeMetricsSeries = []cluster.NodeMetricsTimeSeries{node}
	snap.Events = []cluster.Event{
		{Reason: "BackOff", InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "checkout-7d9"}, LastTimestamp: t0.Add(3 * time.Minute)},
		{Reason: "Pulled", InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "checkout-7d9"}, LastTimestamp: t0.Add(4 * time.Minute)},
	}
	return snap
}

func lane(c *model.IncidentChain, name string) *model.ChainLane {
	for i := range c.Lanes {
		if c.Lanes[i].Entity.Name == name {
			return &c.Lanes[i]
		}
	}
	return nil
}

func TestBuild_RolesOnsetsAndDelays(t *testing.T) {
	node, svc, pod := member("", "node", "worker-1"), member("shop", "service", "checkout"), member("shop", "pod", "checkout-7d9")
	logs := member("shop", "logs", "checkout")
	detail := detailOf(node.EntityKey, svc, pod, node, logs)
	signals := []aiops.MemberSignal{
		{EntityKey: node.EntityKey, Metric: "memory", FirstSeen: t0},
		{EntityKey: pod.EntityKey, Metric: "restarts", FirstSeen: t0.Add(2 * time.Minute)},
		{EntityKey: pod.EntityKey, Metric: "not_ready", FirstSeen: t0.Add(90 * time.Second)},
	}
	c := Build(context.Background(), detail, signals, snapWithSeries(), nil, t0.Add(time.Hour))

	// 时间轴：开始前 8 分钟到恢复后 5 分钟，每分钟一点
	if c.Window.From != "2026-11-30T04:52:00Z" || c.Window.To != "2026-11-30T05:25:00Z" || len(c.Timestamps) != 34 {
		t.Fatalf("时间轴：%+v，%d 点", c.Window, len(c.Timestamps))
	}
	// logs 不画；顺序是 服务 → Pod → 节点
	if len(c.Lanes) != 3 || c.Lanes[0].Type != "service" || c.Lanes[1].Type != "pod" || c.Lanes[2].Type != "node" {
		t.Fatalf("环的顺序：%+v", c.Lanes)
	}
	n, p, s := lane(c, "worker-1"), lane(c, "checkout-7d9"), lane(c, "checkout")
	if n.Role != model.ChainRoleRoot || p.Role != model.ChainRolePropagated || s.Role != model.ChainRoleContext {
		t.Errorf("角色：节点 %s，Pod %s，服务 %s", n.Role, p.Role, s.Role)
	}
	// Pod 的起点取它最早的信号（1 分 30 秒），落在第 9 个点（04:52 起算）
	if p.OnsetIndex == nil || *p.OnsetIndex != 9 || p.DelayFromRootSeconds == nil || *p.DelayFromRootSeconds != 90 {
		t.Errorf("Pod 的起点与延迟：%v %v", p.OnsetIndex, p.DelayFromRootSeconds)
	}
	if n.DelayFromRootSeconds == nil || *n.DelayFromRootSeconds != 0 || s.OnsetIndex != nil || s.DelayFromRootSeconds != nil {
		t.Errorf("源头延迟为 0，没有信号的没有起点：%v %v %v", n.DelayFromRootSeconds, s.OnsetIndex, s.DelayFromRootSeconds)
	}
	if c.PropagationSeconds == nil || *c.PropagationSeconds != 90 {
		t.Errorf("传播时长：%v", c.PropagationSeconds)
	}
	// 节点画内存（快照）；服务交给 WithHistory 按时间轴另取（不用快照）；Pod 没有资源历史
	if s.Status != "unavailable" || s.Reason != model.ChainReasonNoHistory || s.Metric != nil {
		t.Errorf("服务的曲线等着按时间轴另取：%+v", s)
	}
	if n.Metric == nil || n.Metric.Unit != "percent" || p.Status != "unavailable" || p.Reason != model.ChainReasonNoPodMetrics || p.Metric != nil {
		t.Errorf("节点 / Pod：%+v / %+v", n.Metric, p)
	}
	// Pod 的标记只取认识的原因
	if len(p.Marks) != 1 || p.Marks[0].Kind != "backoff" || p.Marks[0].Index != 11 {
		t.Errorf("Pod 的标记：%+v", p.Marks)
	}
}

func TestBuild_NotCoveredBySnapshot(t *testing.T) {
	svc := member("shop", "service", "checkout")
	old := detailOf(svc.EntityKey, svc)
	old.StartedAt = t0.Add(-3 * time.Hour)
	c := Build(context.Background(), old, nil, snapWithSeries(), nil, t0)
	if l := lane(c, "checkout"); l.Status != "unavailable" || l.Reason != model.ChainReasonNoHistory || l.Metric != nil {
		t.Errorf("早于快照保留窗口的事件：%+v", l)
	}
	if c.PropagationSeconds != nil {
		t.Errorf("没有信号时没有传播时长：%v", *c.PropagationSeconds)
	}

	c = Build(context.Background(), detailOf("", svc), nil, nil, nil, t0.Add(time.Hour))
	// 没有快照：服务一行交给 WithHistory 按时间轴另取
	if l := lane(c, "checkout"); l.Status != "unavailable" || l.Reason != model.ChainReasonNoHistory || len(l.Values) != len(c.Timestamps) || l.Marks == nil {
		t.Errorf("没有快照：%+v", l)
	}
}

func TestBuild_ActiveIncidentRunsToNow(t *testing.T) {
	svc := member("shop", "service", "checkout")
	d := detailOf(svc.EntityKey, svc)
	d.ResolvedAt, d.State, d.DurationS = nil, aiops.StateIncident, 600
	c := Build(context.Background(), d, nil, snapWithSeries(), nil, t0.Add(10*time.Minute+30*time.Second))
	if c.Window.To != "2026-11-30T05:10:00Z" {
		t.Errorf("进行中的事件画到现在：%s", c.Window.To)
	}
}

// 每行右侧：当前值（最后一个有值的点）与说明码；被终止过的 Pod 标 killed；三角按事件的次数记
func TestBuild_CurrentNoteAndMarkCount(t *testing.T) {
	node, svc, pod := member("", "node", "worker-1"), member("shop", "service", "checkout"), member("shop", "pod", "checkout-7d9")
	snap := snapWithSeries()
	snap.Events = append(snap.Events, cluster.Event{Reason: "Killing", Count: 4, InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "checkout-7d9"}, LastTimestamp: t0.Add(5 * time.Minute)})
	signals := []aiops.MemberSignal{{EntityKey: node.EntityKey, Metric: "memory", FirstSeen: t0}}
	c := Build(context.Background(), detailOf(node.EntityKey, svc, pod, node), signals, snap, nil, t0.Add(time.Hour))
	n, s, p := lane(c, "worker-1"), lane(c, "checkout"), lane(c, "checkout-7d9")
	if n.Current == nil || n.Current.Value != 50 || n.Current.Unit != "percent" || n.Note != model.ChainNoteOnset {
		t.Errorf("节点：%+v %q", n.Current, n.Note)
	}
	if s.Current != nil || s.Note != model.ChainNoteUnavailable {
		t.Errorf("服务（曲线等 WithHistory 另取）：%+v %q", s.Current, s.Note)
	}
	if p.Current != nil || p.Note != model.ChainNoteKilled {
		t.Errorf("Pod（没有曲线、被终止过）：%+v %q", p.Current, p.Note)
	}
	var killed *model.ChainMark
	for i := range p.Marks {
		if p.Marks[i].Kind == "killed" {
			killed = &p.Marks[i]
		}
	}
	if killed == nil || killed.Count != 4 {
		t.Errorf("三角按次数：%+v", p.Marks)
	}
}

// 同类按起点先后排（没有起点的在后），比源头早的环延迟为负数
func TestBuild_OrderByOnsetAndEarlierThanRoot(t *testing.T) {
	a, b, c3 := member("shop", "pod", "a-pod"), member("shop", "pod", "b-pod"), member("shop", "pod", "c-pod")
	signals := []aiops.MemberSignal{
		{EntityKey: c3.EntityKey, Metric: "restarts", FirstSeen: t0.Add(-2 * time.Minute)},
		{EntityKey: b.EntityKey, Metric: "restarts", FirstSeen: t0},
	}
	c := Build(context.Background(), detailOf(b.EntityKey, a, b, c3), signals, snapWithSeries(), nil, t0.Add(time.Hour))
	if c.Lanes[0].Entity.Name != "c-pod" || c.Lanes[1].Entity.Name != "b-pod" || c.Lanes[2].Entity.Name != "a-pod" {
		t.Errorf("顺序：%s %s %s", c.Lanes[0].Entity.Name, c.Lanes[1].Entity.Name, c.Lanes[2].Entity.Name)
	}
	if d := lane(c, "c-pod").DelayFromRootSeconds; d == nil || *d != -120 {
		t.Errorf("比源头早两分钟：%v", d)
	}
}

// 长窗口（超过 3 小时）用 5 分钟一格，点数有上限；每格取最大值
func TestBuild_StepByWindow(t *testing.T) {
	node := member("", "node", "worker-1")
	d := detailOf(node.EntityKey, node)
	d.State, d.DurationS = aiops.StateIncident, 0
	c := Build(context.Background(), d, nil, snapWithSeries(), nil, t0.Add(5*time.Hour))
	if c.Window.StepSeconds != 300 || len(c.Timestamps) > 100 {
		t.Errorf("5 小时的窗口：步长 %d，%d 点", c.Window.StepSeconds, len(c.Timestamps))
	}
	short := Build(context.Background(), detailOf(node.EntityKey, node), nil, snapWithSeries(), nil, t0.Add(time.Hour))
	if short.Window.StepSeconds != 60 {
		t.Errorf("短窗口一分钟：%d", short.Window.StepSeconds)
	}
}

// 入口一环画错误率（SLO 时序按「命名空间/服务」记，入口实体按后端服务命名）；查不到时仍是 no_series
func TestBuild_IngressLaneErrorRate(t *testing.T) {
	ing, other := member("shop", "ingress", "checkout"), member("shop", "ingress", "unknown")
	svc := member("shop", "service", "checkout")
	detail := detailOf(svc.EntityKey, ing, other, svc)
	snap := snapWithSeries()
	snap.Routes = cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/checkout"}})
	h := &fakeHistory{}
	for i := -30; i <= 30; i++ {
		h.ingressPoints = append(h.ingressPoints, slo.SLOHistoryPoint{Timestamp: t0.Add(time.Duration(i) * time.Minute), ServiceKey: "shop/checkout", ErrorRate: 2.5})
	}
	c := Build(context.Background(), detail, nil, snap, nil, t0.Add(time.Hour))
	WithHistory(context.Background(), c, detail, h, nil, t0.Add(time.Hour))

	l := lane(c, "checkout")
	if l == nil || l.Type != "ingress" {
		t.Fatalf("入口排在最前：%+v", c.Lanes)
	}
	if l.Status != "ok" || l.Metric == nil || l.Metric.Key != model.ChainMetricIngressErrorRate || l.Metric.Unit != "percent" {
		t.Fatalf("入口画错误率：%+v", l)
	}
	if l.Entity.Host != "shop.example.com" {
		t.Errorf("入口行带上域名（链接到域名详情）：%+v", l.Entity)
	}
	if l.Values[0] == nil || *l.Values[0] != 2.5 {
		t.Errorf("错误率的值（百分数）：%v", l.Values[0])
	}
	if u := lane(c, "unknown"); u == nil || u.Status != "unavailable" || u.Reason != model.ChainReasonNoSeries {
		t.Errorf("没有时序的入口：%+v", u)
	}
}

// 库里的根因是滚动后才出问题的新 Pod、旧 Pod 更早出问题：源头取最早的旧 Pod，并标出两者不一致
func TestSourceDetail_EarliestMemberWins(t *testing.T) {
	old, fresh := member("shop", "pod", "api-old"), member("shop", "pod", "api-new")
	logs := member("shop", "logs", "api")
	detail := detailOf(fresh.EntityKey, old, fresh, logs)
	signals := []aiops.MemberSignal{
		{EntityKey: logs.EntityKey, Metric: "log_error_count", FirstSeen: t0.Add(-time.Hour)}, // 不画成一环的成员不当源头
		{EntityKey: old.EntityKey, Metric: "container_anomaly", FirstSeen: t0},
		{EntityKey: fresh.EntityKey, Metric: "is_running", FirstSeen: t0.Add(3 * time.Hour)},
	}
	got, disagree := SourceDetail(detail, signals)
	if got.RootCause != old.EntityKey || !disagree {
		t.Fatalf("源头应是 api-old 且标出不一致：%s %v", got.RootCause, disagree)
	}
	if detail.RootCause != fresh.EntityKey {
		t.Error("不改传进来的详情")
	}
	c := Build(context.Background(), got, signals, snapWithSeries(), nil, t0.Add(4*time.Hour))
	if lane(c, "api-old").Role != model.ChainRoleRoot || lane(c, "api-new").Role != model.ChainRolePropagated {
		t.Errorf("角色：old=%s new=%s", lane(c, "api-old").Role, lane(c, "api-new").Role)
	}
	if d := lane(c, "api-new").DelayFromRootSeconds; d == nil || *d != 3*3600 {
		t.Errorf("新 Pod 比源头晚 3 小时：%v", d)
	}

	same, disagree := SourceDetail(detailOf(old.EntityKey, old, fresh), signals)
	if same.RootCause != old.EntityKey || disagree {
		t.Errorf("根因就是最早的：%s %v", same.RootCause, disagree)
	}
}

// 一环的对象还在不在集群里（按快照）：不在的名字不做成链接、删掉的 Pod 不给看日志；没有快照时说不准，照旧当在
func TestBuild_EntityPresent(t *testing.T) {
	gone, here, node := member("shop", "pod", "web-gone"), member("shop", "pod", "checkout-7d9"), member("", "node", "worker-1")
	snap := snapWithSeries()
	snap.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-7d9"}}}
	snap.Nodes = []cluster.Node{{Summary: cluster.NodeSummary{Name: "worker-1"}}}
	c := Build(context.Background(), detailOf(here.EntityKey, gone, here, node), nil, snap, nil, t0.Add(time.Hour))
	if lane(c, "web-gone").Entity.Present || !lane(c, "checkout-7d9").Entity.Present || !lane(c, "worker-1").Entity.Present {
		t.Errorf("在不在：%+v / %+v / %+v", lane(c, "web-gone").Entity, lane(c, "checkout-7d9").Entity, lane(c, "worker-1").Entity)
	}
	c = Build(context.Background(), detailOf(here.EntityKey, gone), nil, nil, nil, t0.Add(time.Hour))
	if !lane(c, "web-gone").Entity.Present {
		t.Errorf("没有快照时当在：%+v", lane(c, "web-gone").Entity)
	}
}

// 成员都是画不成曲线的种类（Job / 定时任务）时，链是空的：标出原因，页面指到下面的关键证据
func TestMarkEmpty_NoDrawableMembers(t *testing.T) {
	job := member("ops", "cronjob", "backup")
	d := detailOf(job.EntityKey, job)
	c := Build(context.Background(), d, nil, snapWithSeries(), nil, t0.Add(time.Hour))
	MarkEmpty(c, d)
	if len(c.Lanes) != 0 || c.EmptyReason != model.ChainEmptyNoDrawableMembers {
		t.Errorf("Job 事件：%d 行，原因 %q", len(c.Lanes), c.EmptyReason)
	}
	svc := member("shop", "service", "checkout")
	d = detailOf(svc.EntityKey, svc)
	c = Build(context.Background(), d, nil, snapWithSeries(), nil, t0.Add(time.Hour))
	MarkEmpty(c, d)
	if c.EmptyReason != "" {
		t.Errorf("有行时不标：%q", c.EmptyReason)
	}
}
