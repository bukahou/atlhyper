package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 服务的事件按它背后的工作负载认发布：工作负载自己好着（副本都就绪，只是请求在失败）时，同一次同步发布的几个服务归成一组。
// 不归的：服务与它自己的工作负载（那是同一件事，不是几个）、一个服务背后有两个工作负载的、没发布过的
func TestCoGroups_SameReleaseServices(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	start := base.Add(time.Minute)
	type opened struct{ kind, name string }
	for _, c := range []struct {
		name string
		open []opened
		want int // 组里几起
	}{
		{"三个服务", []opened{{"service", "cart"}, {"service", "orders"}, {"service", "catalog"}}, 3},
		{"服务与它自己的工作负载，服务先开", []opened{{"service", "cart"}, {"statefulset", "cart"}}, 0},
		{"服务与它自己的工作负载，工作负载先开", []opened{{"statefulset", "cart"}, {"service", "cart"}}, 0},
		{"一个服务与另一个工作负载", []opened{{"service", "cart"}, {"statefulset", "orders"}}, 2},
		{"背后有两个工作负载的服务", []opened{{"service", "mixed"}, {"statefulset", "orders"}}, 0},
		{"没发布过的服务", []opened{{"service", "other"}, {"service", "cart"}}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newIncidentEngine(openIncidentRepo(t))
			e.coGroups = cogroup.NewTracker()
			releases := fakeReleases{}
			e.releases = releases
			for _, name := range []string{"cart", "orders", "catalog"} {
				releases.add("shop/statefulset/"+name, base, "shop", "abc1234")
			}
			snap, graph := &cluster.ClusterSnapshot{}, aiops.NewDependencyGraph("c1")
			for service, owners := range map[string][]string{"cart": {"cart"}, "orders": {"orders"}, "catalog": {"catalog"}, "other": {"other"}, "mixed": {"cart", "orders"}} {
				graph.AddNode("shop/service/"+service, "service", "shop", service, nil)
				for _, owner := range owners {
					pod := owner + "-0"
					if service == owner {
						snap.Pods = append(snap.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: pod, OwnerKind: "StatefulSet", OwnerName: owner}})
					}
					graph.AddNode("shop/pod/"+pod, "pod", "shop", pod, nil)
					graph.AddEdge("shop/service/"+service, "shop/pod/"+pod, "selects", 1)
				}
			}
			e.store, e.corr = replicaSnapStore{snap: snap}, correlator.NewCorrelator()
			e.corr.Update("c1", graph)
			grouped := 0
			e.SubscribeCoGroups(func(aiops.IncidentCoGroupMember) { grouped++ })
			for i, o := range c.open {
				tr := workloadCreated("inc-"+o.kind+"-"+o.name, o.name, start, start.Add(2*time.Minute+time.Duration(i)*10*time.Second))
				tr.SubjectKey = "shop/" + o.kind + "/" + o.name
				e.sm.RestoreEntry(&aiops.StateMachineEntry{ClusterID: "c1", SubjectKey: tr.SubjectKey, CurrentState: aiops.StateWarning, IncidentID: tr.IncidentID})
				e.OnTransition(e.bgCtx, tr, nil)
			}
			if grouped != c.want {
				t.Errorf("归进组里 %d 起，应为 %d", grouped, c.want)
			}
		})
	}
}
