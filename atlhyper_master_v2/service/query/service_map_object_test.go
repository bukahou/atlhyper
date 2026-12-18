package query

import (
	"sort"
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 入口连到依赖图上的哪个服务：路由的后端（K8s Service）与图上的服务按完整的对象身份（落点的 K8s 命名空间 / 类型 / 名字）对上。
// 图上 shop/checkout、shop/gateway 分别落在 team-a、team-b 的同名工作负载 api：后端 shop/api（认到 shop 的 api）不是它们俩；
// 后端 team-a/api（认到 team-a 的 api）是 checkout
func TestServiceMap_EntryMatchesFullObject(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Name: "api", Namespace: "shop"}},
			{Summary: cluster.DeploymentSummary{Name: "api", Namespace: "team-a"}},
			{Summary: cluster.DeploymentSummary{Name: "api", Namespace: "team-b"}},
		},
		Routes: []cluster.HostRoute{
			{Host: "a.example.com", Backends: []string{"shop/api"}},
			{Host: "b.example.com", Backends: []string{"team-a/api"}},
		},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{
				{Namespace: "shop", Name: "checkout", K8sNamespace: "team-a", WorkloadKind: "Deployment", WorkloadName: "api"},
				{Namespace: "shop", Name: "gateway", K8sNamespace: "team-b", WorkloadKind: "Deployment", WorkloadName: "api"},
			},
			APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{
				{Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service", SuccessRate: 1},
				{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service", SuccessRate: 1},
			}},
		},
	}
	m := serviceMap(snap, nil, nil)
	var edges []string
	for _, e := range m.Edges {
		edges = append(edges, e.Source+"→"+e.Target)
	}
	sort.Strings(edges)
	if len(edges) != 1 || edges[0] != "entry:b.example.com→shop/checkout" {
		t.Errorf("只连 b.example.com → checkout：%v", edges)
	}
}
