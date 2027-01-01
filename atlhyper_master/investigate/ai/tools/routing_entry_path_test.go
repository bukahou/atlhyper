package tools

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

type fakeRoutingEntryPaths struct{ declared []model.EntryComponentView }

func (f fakeRoutingEntryPaths) ForIncident(_ context.Context, _, subject string, probeHosts []string, snap *cluster.ClusterSnapshot) *entrypath.Path {
	hosts, _ := entrypath.IncidentHosts(subject, probeHosts, snap)
	return &entrypath.Path{Hosts: hosts, Declared: f.declared, Routes: []entrypath.ObjectRef{{Kind: "HTTPRoute", Namespace: "shop", Name: "web"}},
		Gateways: []model.EntryGateway{{Namespace: "gw", Name: "main", WorkloadUnknown: serviceresolve.GatewayWorkloadNoSelector}}}
}

// 按域名查 query_routing 时带上这个入口从外面进来经过的组件（自动推的与集群设置里声明的）
func TestQueryRouting_HostCarriesEntryPath(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Routes: cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/web"}})}
	reg := toolkit.NewRegistry()
	reg.Register(serviceTools(Deps{Snapshots: fakeSnaps{snap}, EntryPaths: fakeRoutingEntryPaths{
		declared: []model.EntryComponentView{{Namespace: "edge", Kind: "Deployment", Name: "tunnel", Note: "公网流量先经过它"}},
	}})...)
	out, err := execTool(context.Background(), reg, "c1", allowAll, "query_routing", `{"host":"shop.example.com"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"entryPath"`, `"tunnel"`, `"gw"`, "所有从外面进来的入口都经过"} {
		if !strings.Contains(out, want) {
			t.Errorf("按域名查应带上入口路径 %q：%s", want, out)
		}
	}
	// 不按域名查（列全部、按服务查）不带
	if out, _ := execTool(context.Background(), reg, "c1", allowAll, "query_routing", `{}`); strings.Contains(out, `"entryPath"`) {
		t.Errorf("列全部时不带：%s", out)
	}
}
