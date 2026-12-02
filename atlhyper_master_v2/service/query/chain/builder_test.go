package chain

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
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
	// 服务画 P95、节点画内存；Pod 没有资源历史
	if s.Status != "ok" || s.Metric == nil || s.Metric.Key != "service.p95" || s.Values[8] == nil || *s.Values[8] != 100 {
		t.Errorf("服务的曲线：%+v", s)
	}
	if n.Metric == nil || n.Metric.Unit != "percent" || p.Status != "unavailable" || p.Reason != model.ChainReasonNoPodMetrics || p.Metric != nil {
		t.Errorf("节点 / Pod：%+v / %+v", n.Metric, p)
	}
	// Pod 的标记只取认识的原因
	if len(p.Marks) != 1 || p.Marks[0].Kind != "backoff" || p.Marks[0].Index != 11 {
		t.Errorf("Pod 的标记：%+v", p.Marks)
	}
}

func TestBuild_OutOfWindowAndNoSnapshot(t *testing.T) {
	svc := member("shop", "service", "checkout")
	old := detailOf(svc.EntityKey, svc)
	old.StartedAt = t0.Add(-3 * time.Hour)
	c := Build(context.Background(), old, nil, snapWithSeries(), nil, t0)
	if l := lane(c, "checkout"); l.Status != "unavailable" || l.Reason != model.ChainReasonOutOfWindow || l.Metric != nil {
		t.Errorf("早于快照保留窗口的事件：%+v", l)
	}
	if c.PropagationSeconds != nil {
		t.Errorf("没有信号时没有传播时长：%v", *c.PropagationSeconds)
	}

	c = Build(context.Background(), detailOf("", svc), nil, nil, nil, t0.Add(time.Hour))
	if l := lane(c, "checkout"); l.Status != "unavailable" || l.Reason != model.ChainReasonNoSeries || len(l.Values) != len(c.Timestamps) || l.Marks == nil {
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
