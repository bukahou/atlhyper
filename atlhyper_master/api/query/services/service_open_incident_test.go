package services

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// openIncidentEngine 有一起进行中的事件、源头是 shop/checkout（prod），它眼下的风险分已经不高
type openIncidentEngine struct{ aiops.Engine }

func (openIncidentEngine) GetEntityRisks(string, string, int) []*aiops.EntityRisk {
	return []*aiops.EntityRisk{{EntityKey: aiops.ServiceKey("shop", "checkout", "prod"), EntityType: "service", RiskLevel: "healthy"}}
}
func (openIncidentEngine) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return []*aiops.Incident{{ID: "inc-9", RootCause: aiops.ServiceKey("shop", "checkout", "prod")}}, 1, nil
}
func (openIncidentEngine) GetBaseline(string, string) *aiops.EntityBaseline { return nil }
func (openIncidentEngine) GetGraph(string) *aiops.DependencyGraph           { return nil }

// 清单、详情、依赖图对同一个服务说的状态一样
func TestOpenIncident_ListDetailMapAgree(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", Environment: "prod", SpanCount: 100, SuccessRate: 1}},
		APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{{Id: apm.ServiceNodeID("shop", "checkout", "prod"), Name: "checkout", Namespace: "shop", Environment: "prod", Type: "service", SuccessRate: 1}}},
	}}
	q := NewServicesQuery(&querytest.SnapStore{Snap: snap}, openIncidentEngine{})
	want := model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceOpenIncident}
	list, err := q.ListServiceRows(context.Background(), "c1", nil, apm.ServiceScope{})
	if err != nil || list.Items[0].Status != want {
		t.Fatalf("清单：%+v %v", list, err)
	}
	d, err := q.GetServiceDetail(context.Background(), "c1", "shop", "checkout", nil, nil)
	if err != nil || d.Service.Status != want || d.Service.IncidentID != "inc-9" {
		t.Errorf("详情：%+v %v", d.Service, err)
	}
	m, err := q.GetServiceMap(context.Background(), "c1", nil)
	if err != nil || m.Nodes[0].Status != want {
		t.Errorf("依赖图：%+v %v", m.Nodes, err)
	}
}
