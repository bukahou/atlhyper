package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/nodedown"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

func cartWith(created time.Time, desired, available int32) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{
		Namespace: "shop", Name: "cart", Replicas: desired, Available: available, CreatedAt: created}}}}
}

// 工作负载什么时候算确定全断：有过能接请求的副本、连着三分钟一个都没有
func TestWorkloadOutages(t *testing.T) {
	start := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	old, fresh := start.Add(-24*time.Hour), start.Add(-time.Minute)
	type step struct {
		after              time.Duration // 从开始算
		desired, available int32
		notCollected       bool
	}
	for _, c := range []struct {
		name    string
		created time.Time
		steps   []step
		want    bool
	}{
		{"断满三分钟", old, []step{{0, 2, 2, false}, {10 * time.Second, 2, 0, false}, {100 * time.Second, 2, 0, false}, {190 * time.Second, 2, 0, false}}, true},
		{"断了不到三分钟", old, []step{{0, 1, 1, false}, {10 * time.Second, 1, 0, false}, {90 * time.Second, 1, 0, false}, {170 * time.Second, 1, 0, false}}, false},
		{"中间好过一下", old, []step{{0, 1, 0, false}, {80 * time.Second, 1, 1, false}, {150 * time.Second, 1, 0, false}, {230 * time.Second, 1, 0, false}}, false},
		{"还有一个在接请求", old, []step{{0, 3, 1, false}, {80 * time.Second, 3, 1, false}, {160 * time.Second, 3, 1, false}, {240 * time.Second, 3, 1, false}}, false},
		{"主控刚起来就看到断着", old, []step{{0, 1, 0, false}, {90 * time.Second, 1, 0, false}, {180 * time.Second, 1, 0, false}}, true},
		{"刚建出来、还没起来过", fresh, []step{{0, 1, 0, false}, {90 * time.Second, 1, 0, false}, {180 * time.Second, 1, 0, false}, {260 * time.Second, 1, 0, false}}, false},
		{"停着的开起来、还没起来过", old, []step{{0, 0, 0, false}, {80 * time.Second, 1, 0, false}, {160 * time.Second, 1, 0, false}, {240 * time.Second, 1, 0, false}, {320 * time.Second, 1, 0, false}}, false},
		{"中间两分钟没有数据", old, []step{{0, 1, 0, false}, {80 * time.Second, 1, 0, false}, {200 * time.Second, 1, 0, false}}, false},
		{"这一类没采到的那一轮不判", old, []step{{0, 1, 0, false}, {90 * time.Second, 1, 0, false}, {180 * time.Second, 1, 0, true}}, false},
		{"漏采一轮接着算", old, []step{{0, 1, 0, false}, {90 * time.Second, 1, 0, false}, {130 * time.Second, 1, 0, true}, {180 * time.Second, 1, 0, false}}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var o workloadOutages
			var got bool
			for _, s := range c.steps {
				snap := cartWith(c.created, s.desired, s.available)
				if s.notCollected {
					snap.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindDeployments}}
				}
				got = o.observe("c1", snap, start.Add(s.after))["shop/deployment/cart"]
			}
			if got != c.want {
				t.Errorf("最后一轮判成全断 = %v，应为 %v", got, c.want)
			}
		})
	}
}

// 节点失联满两分半才标；回来了、余波里的不标
func TestMarkAllDown_Nodes(t *testing.T) {
	now := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		ep   nodedown.Episode
		want bool
	}{
		{"失联三分钟", nodedown.Episode{Node: "node-1", Since: now.Add(-3 * time.Minute)}, true},
		{"失联两分钟", nodedown.Episode{Node: "node-1", Since: now.Add(-2 * time.Minute)}, false},
		{"断了三分钟、已经回来", nodedown.Episode{Node: "node-1", Since: now.Add(-3 * time.Minute), BackAt: now.Add(-10 * time.Second)}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			key := aiops.EntityKey("", "node", "node-1")
			risks := map[string]*aiops.SubjectRisk{key: {SubjectKey: key}}
			(&engine{}).markAllDown("c1", &cluster.ClusterSnapshot{}, risks, []nodedown.Episode{c.ep}, now)
			if risks[key].AllDown != c.want {
				t.Errorf("标成全断 = %v，应为 %v", risks[key].AllDown, c.want)
			}
		})
	}
}

// 计划内的中断、从外面打不开的入口已经归在它下面告诉过人的：不标；入口是计划内的、不归在它下面的：照标
func TestMarkAllDown_PlannedOrToldByEntry(t *testing.T) {
	for _, c := range []struct {
		name                    string
		entry, linked           bool
		workloadPlan, entryPlan bool
		want                    bool
	}{
		{name: "只有它自己", want: true},
		{name: "它是计划内的", workloadPlan: true},
		{name: "入口归在它下面", entry: true, linked: true},
		{name: "入口归在它下面，入口是计划内的", entry: true, linked: true, entryPlan: true, want: true},
		{name: "入口没归在它下面", entry: true, want: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := linkEngine(t, openIncidentRepo(t))
			openGateway(e, linkT0)
			if c.entry {
				openDetector(e, entryIncident, entrySubject, linkT0.Add(53*time.Second))
			}
			if c.linked {
				e.updateLinks(linkCluster, linkSubjects, linkT0.Add(time.Minute))
			}
			for id, planned := range map[string]bool{gwIncidentID: c.workloadPlan, entryIncident: c.entryPlan} {
				if planned {
					e.expected.put(id, &expectedIncident{clusterID: linkCluster, interruption: *releasing(linkT0.Add(time.Hour))})
				}
			}
			if got := !e.plannedOrTold(linkCluster, gwSubject); got != c.want {
				t.Errorf("要不要标 = %v，应为 %v", got, c.want)
			}
		})
	}
}
