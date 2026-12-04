package tools

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// fakeEntityRisks 只有给定实体键的风险详情
type fakeEntityRisks map[string]*aiops.EntityRiskDetail

func (f fakeEntityRisks) GetClusterRisk(string) *aiops.ClusterRisk               { return nil }
func (f fakeEntityRisks) GetEntityRisks(string, string, int) []*aiops.EntityRisk { return nil }
func (f fakeEntityRisks) GetEntityRisk(_, key string) *aiops.EntityRiskDetail    { return f[key] }
func (f fakeEntityRisks) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return nil, 0, nil
}

// 引擎里 K8s Service 并到了链路名的实体上：模型给 K8s 名也查得到那个实体
func TestEntityDetail_ServiceByK8sName(t *testing.T) {
	traced := aiops.EntityKey("shop", "service", "gateway-dev")
	risks := fakeEntityRisks{traced: {EntityRisk: aiops.EntityRisk{EntityKey: traced, EntityType: "service", Namespace: "shop", Name: "gateway-dev", RFinal: 0.4}}}
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway"}}},
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}}},
		OTel:        &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-dev", Workload: "gateway"}}},
	}
	for _, tl := range aiopsTools(Deps{AIOps: risks, Snapshots: fakeSnaps{snap}}) {
		if tl.Name() != "get_entity_detail" {
			continue
		}
		all := func(string) bool { return true }
		out, err := tl.Call(context.Background(), "c1", all, []byte(`{"entity_type":"service","entity_name":"gateway","namespace":"shop"}`))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, `"entityKey":"shop/service/gateway-dev"`) {
			t.Errorf("K8s 名应查到链路名实体：%s", out)
		}
		return
	}
	t.Fatal("没有 get_entity_detail 工具")
}
