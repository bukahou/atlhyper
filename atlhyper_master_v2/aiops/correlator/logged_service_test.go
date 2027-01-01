package correlator

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
	logmodel "AtlHyper/model_v3/log"
)

// logsOTel 只有日志概要（与 Agent 报上来的同形：按服务的 ERROR 条数，命名空间与 APM 服务同一取法）
func logsOTel(services ...logmodel.ServiceErrorCount) *cluster.OTelSnapshot {
	return &cluster.OTelSnapshot{LogsSummary: &logmodel.Summary{
		TotalEntries: 100, SeverityCounts: map[string]int64{"ERROR": 10}, ServiceErrors: services,
	}}
}

// 只靠错误日志露面的服务（没有链路数据、集群里也没有对应的 K8s Service）：照样是依赖图上的服务实体，
// 它的错误日志条数异常（落在「命名空间 + 服务名」上）才评得到分
func TestBuildFromSnapshot_LoggedOnlyServiceIsNode(t *testing.T) {
	g := BuildFromSnapshot("c1", &cluster.ClusterSnapshot{}, logsOTel(
		logmodel.ServiceErrorCount{Namespace: "shop", Service: "worker", Count: 12},
		logmodel.ServiceErrorCount{Namespace: "", Service: "cron-runner", Count: 3},
	), nil)
	want := []string{aiops.EntityKey("", "service", "cron-runner"), "shop/service/worker"}
	if got := serviceNodes(g); !equalStringSlices(got, want) {
		t.Fatalf("服务节点 = %v, want %v", got, want)
	}
	if n := g.Nodes["shop/service/worker"]; n.Namespace != "shop" || n.Name != "worker" {
		t.Errorf("节点 = %+v", n)
	}
}

// 同名不同命名空间：各是各的实体
func TestBuildFromSnapshot_LoggedSameNameDifferentNamespace(t *testing.T) {
	g := BuildFromSnapshot("c1", &cluster.ClusterSnapshot{}, logsOTel(
		logmodel.ServiceErrorCount{Namespace: "shop", Service: "worker", Count: 1},
		logmodel.ServiceErrorCount{Namespace: "pay", Service: "worker", Count: 1},
	), nil)
	if got := serviceNodes(g); !equalStringSlices(got, []string{"pay/service/worker", "shop/service/worker"}) {
		t.Errorf("服务节点 = %v", got)
	}
}

// 对照：有链路数据的服务（日志里也有它）与原来一模一样；没有按服务的计数（旧版 Agent）时与原来一模一样
func TestBuildFromSnapshot_LoggedServicesKeepExistingGraph(t *testing.T) {
	traced := &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "gateway"}}}
	withLogs := logsOTel(logmodel.ServiceErrorCount{Namespace: "shop", Service: "gateway", Count: 40})
	withLogs.APMServices = traced.APMServices
	tracedWithSummary := logsOTel()
	tracedWithSummary.APMServices = traced.APMServices
	if a, b := Fingerprint(BuildFromSnapshot("c1", &cluster.ClusterSnapshot{}, tracedWithSummary, nil)),
		Fingerprint(BuildFromSnapshot("c1", &cluster.ClusterSnapshot{}, withLogs, nil)); a != b {
		t.Error("日志里的服务已在图上时不应改变依赖图")
	}
	oldAgent := logsOTel()
	oldAgent.LogsSummary.ServiceErrors = nil
	if got := serviceNodes(BuildFromSnapshot("c1", &cluster.ClusterSnapshot{}, oldAgent, nil)); len(got) != 0 {
		t.Errorf("旧版 Agent 不带按服务的计数：不应多出服务节点 %v", got)
	}
}

// 能对应到 K8s Service 的只有一个节点：日志里的名字与 K8s Service 同名、或名字不同但认到同一个工作负载，都不另成节点
func TestBuildFromSnapshot_LoggedServiceMappedToK8sServiceOneNode(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout"}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "checkout-5c", OwnerKind: "Deployment", OwnerName: "checkout"}}},
		Pods: []cluster.Pod{{
			Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-5c-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-5c"},
			Labels:  map[string]string{"app": "checkout"},
		}},
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout-svc"}, Selector: map[string]string{"app": "checkout"}}},
	}
	g := BuildFromSnapshot("c1", snap, logsOTel(
		logmodel.ServiceErrorCount{Namespace: "shop", Service: "checkout-svc", Count: 5}, // 与 K8s Service 同名
		logmodel.ServiceErrorCount{Namespace: "shop", Service: "checkout", Count: 5},     // 名字不同，按工作负载名认到同一个
	), nil)
	if got := serviceNodes(g); !equalStringSlices(got, []string{"shop/service/checkout-svc"}) {
		t.Errorf("服务节点 = %v, want 只有 shop/service/checkout-svc", got)
	}
}

// 认没认到同一个工作负载按完整的对象身份（落点的 K8s 命名空间/类型/名字）比：日志里的服务落在另一个 K8s 命名空间、
// 那里的工作负载与某个 K8s Service 背后的同名，不是同一个，照样另成节点。对照：落在同一个 K8s 命名空间的照旧不另成节点
func TestBuildFromSnapshot_LoggedServiceSameWorkloadNameOtherK8sNamespace(t *testing.T) {
	deployIn := func(ns string) ([]cluster.Deployment, []cluster.ReplicaSet, []cluster.Pod) {
		return []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: ns, Name: "checkout"}}},
			[]cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: ns, Name: "checkout-5c", OwnerKind: "Deployment", OwnerName: "checkout"}}},
			[]cluster.Pod{{
				Summary: cluster.PodSummary{Namespace: ns, Name: "checkout-5c-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-5c"},
				Labels:  map[string]string{"app": "checkout"},
			}}
	}
	snap := &cluster.ClusterSnapshot{
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout-svc"}, Selector: map[string]string{"app": "checkout"}}},
	}
	for _, ns := range []string{"shop", "team-b"} {
		d, rs, pods := deployIn(ns)
		snap.Deployments, snap.ReplicaSets, snap.Pods = append(snap.Deployments, d...), append(snap.ReplicaSets, rs...), append(snap.Pods, pods...)
	}
	otel := logsOTel(
		logmodel.ServiceErrorCount{Namespace: "shop", Service: "checkout-worker", Count: 5}, // 落在 team-b 的 checkout
		logmodel.ServiceErrorCount{Namespace: "shop", Service: "checkout-alias", Count: 5},  // 对照：落在 shop 的 checkout
	)
	otel.ServiceWorkloads = []apm.ServiceWorkload{
		{Namespace: "shop", Service: "checkout-worker", K8sNamespace: "team-b", Workload: "checkout"},
		{Namespace: "shop", Service: "checkout-alias", Workload: "checkout"},
	}
	snap.OTel = otel
	if w := serviceresolve.Of(snap).ResolveService("shop", "checkout-worker"); w.ObjectKey() != "team-b/Deployment/checkout" {
		t.Fatalf("前置：checkout-worker 落在 team-b：%+v", w)
	}
	g := BuildFromSnapshot("c1", snap, otel, nil)
	if got := serviceNodes(g); !equalStringSlices(got, []string{"shop/service/checkout-svc", "shop/service/checkout-worker"}) {
		t.Errorf("服务节点 = %v, want checkout-svc 与 checkout-worker（checkout-alias 与 checkout-svc 是同一个工作负载，不另成节点）", got)
	}
}
