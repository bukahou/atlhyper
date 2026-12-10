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
		if !strings.Contains(out, "shop/service/gateway-dev") {
			t.Errorf("K8s 名应查到链路名实体：%s", out)
		}
		return
	}
	t.Fatal("没有 get_entity_detail 工具")
}

// 给模型看的实体风险：对象、指标、关系、等级都是能直接写进正文的说法；实体键只在注明「调工具时用」的那一处
func TestEntityDetail_ReadableForModel(t *testing.T) {
	pod := aiops.EntityKey("atlhyper-dev", "pod", "plan-sandbox-1")
	node := aiops.EntityKey("", "node", "desk-zero")
	risks := fakeEntityRisks{pod: {
		EntityRisk: aiops.EntityRisk{EntityKey: pod, EntityType: "pod", Namespace: "atlhyper-dev", Name: "plan-sandbox-1", RFinal: 0.74, RiskLevel: "high"},
		Metrics: []*aiops.AnomalyResult{
			{EntityKey: pod, MetricName: "container_anomaly", IsAnomaly: true, Detail: "容器 web: CrashLoopBackOff"},
			{EntityKey: pod, MetricName: "critical_event", IsAnomaly: true, Detail: "BackOff: Back-off restarting failed container"},
			{EntityKey: pod, MetricName: "restart_count", IsAnomaly: true, CurrentValue: 13, Baseline: 0, Deviation: aiops.MaxDeviation},
		},
		CausalTree:  []*aiops.CausalTreeNode{{EntityKey: node, EntityType: "node", RFinal: 0.1, EdgeType: "runs_on", Direction: "upstream"}},
		Propagation: []*aiops.PropagationPath{{From: node, To: pod, EdgeType: "runs_on", Contribution: 0.05}},
	}}
	for _, tl := range aiopsTools(Deps{AIOps: risks}) {
		if tl.Name() != "get_entity_detail" {
			continue
		}
		out, err := tl.Call(context.Background(), "c1", func(string) bool { return true }, []byte(`{"entity_type":"pod","entity_name":"plan-sandbox-1","namespace":"atlhyper-dev"}`))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Pod atlhyper-dev/plan-sandbox-1", "风险分 74", "高", "容器异常", "K8s 事件", "重启次数", "节点 desk-zero", "运行在", "上游"} {
			if !strings.Contains(out, want) {
				t.Errorf("缺「%s」：\n%s", want, out)
			}
		}
		for _, internal := range []string{"rFinal", "container_anomaly", "critical_event", "restart_count", "runs_on", "upstream", "_cluster/", "riskLevel", "\"high\""} {
			if strings.Contains(out, internal) {
				t.Errorf("给人读的部分出现内部写法「%s」：\n%s", internal, out)
			}
		}
		if strings.Count(out, pod) != 1 {
			t.Errorf("实体键只在「调工具时用」那一处出现：\n%s", out)
		}
		return
	}
	t.Fatal("没有 get_entity_detail 工具")
}
