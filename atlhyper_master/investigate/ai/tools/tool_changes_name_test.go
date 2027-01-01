package tools

import (
	"context"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
	"AtlHyper/model_v3/testtools"
)

// namedSnapshot 链路里的服务名与工作负载不同名：checkout-svc → Deployment checkout；ledger 两个环境落在两个工作负载；
// orders 是 K8s Service 名（选择器选中 orders-api 的 Pod）；queue 只有同名的 StatefulSet；ghost 链路里有、对不上工作负载
func namedSnapshot() *cluster.ClusterSnapshot {
	dep := func(ns, name string) cluster.Deployment {
		return cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: ns, Name: name}}
	}
	return &cluster.ClusterSnapshot{
		Deployments:  []cluster.Deployment{dep("shop", "checkout"), dep("shop", "ledger-a"), dep("shop", "ledger-b"), dep("shop", "orders-api"), dep("shop", "payment-gateway"), dep("lab", "tool-runner")},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "queue"}}},
		ReplicaSets:  []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "orders-api-7c9", OwnerKind: "Deployment", OwnerName: "orders-api"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "orders-api-7c9-x", OwnerKind: "ReplicaSet", OwnerName: "orders-api-7c9"},
			Labels: map[string]string{"app": "orders-api"}}},
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "orders"}, Selector: map[string]string{"app": "orders-api"}}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Namespace: "shop", Name: "checkout-svc", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "checkout"},
			{Namespace: "shop", Name: "ledger", Environment: "blue", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "ledger-a"},
			{Namespace: "shop", Name: "ledger", Environment: "green", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "ledger-b"},
			{Namespace: "shop", Name: "ghost"},
			{Namespace: "shop", Name: "probe-svc", K8sNamespace: "lab", WorkloadKind: "Deployment", WorkloadName: "tool-runner"},
		}},
	}
}

func rolloutOf(key string) model.ChangeItem {
	return model.ChangeItem{ID: key, At: "2026-12-08T02:40:00Z", Kind: "rollout", Entity: model.ChangeEntity{Key: key}, Detail: []byte(`{"resourcesChanged":true}`)}
}

func changesByName(t *testing.T, snap *cluster.ClusterSnapshot, entity string, byKey map[string][]model.ChangeItem) (string, *keyedChangesReader) {
	t.Helper()
	r := &keyedChangesReader{byKey: byKey}
	out, err := listChanges(context.Background(), r, snap, "c1", changesParams{Entity: entity, SinceMinutes: 60}, ownerNow, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out, r
}

// 用链路里的服务名（写成 Deployment 或服务）查：按服务与工作负载的对应认到 Deployment，查它的变更，写明是按哪个名字认的
func TestListChanges_TracedServiceName(t *testing.T) {
	for _, entity := range []string{"shop/deployment/checkout-svc", "shop/service/checkout-svc", "shop/statefulset/checkout-svc", "shop/checkout-svc", "checkout-svc"} {
		out, r := changesByName(t, namedSnapshot(), entity, map[string][]model.ChangeItem{"shop/deployment/checkout": {rolloutOf("shop/deployment/checkout")}})
		if !slices.Contains(r.queriedKeys(), "shop/deployment/checkout") {
			t.Errorf("%s：没有查 Deployment shop/checkout：%v", entity, r.queriedKeys())
		}
		for _, want := range []string{"checkout-svc", "链路里的服务名", "Deployment shop/checkout", "改了资源申请或上限"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s：缺 %q：\n%s", entity, want, out)
			}
		}
	}
	// 认到了、它这段时间真的没有变更：说的是认到的那一个
	out, _ := changesByName(t, namedSnapshot(), "shop/deployment/checkout-svc", nil)
	if !strings.Contains(out, "Deployment shop/checkout") || !strings.Contains(out, "最近 60 分钟没有变更") {
		t.Errorf("认到的那一个没有变更：\n%s", out)
	}
}

// K8s Service 名、同名的别种工作负载：同样认得，写明按什么认的
func TestListChanges_ServiceAndOtherKind(t *testing.T) {
	out, r := changesByName(t, namedSnapshot(), "shop/deployment/orders", nil)
	if !slices.Contains(r.queriedKeys(), "shop/deployment/orders-api") || !strings.Contains(out, "K8s Service") || !strings.Contains(out, "Deployment shop/orders-api") {
		t.Errorf("K8s Service 名：%v\n%s", r.queriedKeys(), out)
	}
	out, r = changesByName(t, namedSnapshot(), "shop/deployment/queue", nil)
	if !slices.Contains(r.queriedKeys(), "shop/statefulset/queue") || !strings.Contains(out, "没有 Deployment shop/queue") || !strings.Contains(out, "StatefulSet shop/queue") {
		t.Errorf("同名的是 StatefulSet：%v\n%s", r.queriedKeys(), out)
	}
}

// 同名服务在几个环境落在不同的工作负载：都查，都写出来，不挑一个
func TestListChanges_ServiceInSeveralEnvironments(t *testing.T) {
	out, r := changesByName(t, namedSnapshot(), "shop/service/ledger", nil)
	for _, w := range []string{"ledger-a", "ledger-b"} {
		if !slices.Contains(r.queriedKeys(), "shop/deployment/"+w) || !strings.Contains(out, "Deployment shop/"+w) {
			t.Errorf("%s 没有查到：%v\n%s", w, r.queriedKeys(), out)
		}
	}
}

// 认不到时写集群里没有叫这个的、给出最像的几个；⛔ 不说没有变更（没查到对象与查了没有变更是两回事）
func TestListChanges_UnknownNameGivesClosest(t *testing.T) {
	out, _ := changesByName(t, namedSnapshot(), "shop/deployment/payment-gatewy", nil)
	if !strings.Contains(out, "集群里现在没有 Deployment shop/payment-gatewy") || !strings.Contains(out, "Deployment shop/payment-gateway") {
		t.Errorf("写明没有、给最像的：\n%s", out)
	}
	if strings.Contains(out, "没有变更") {
		t.Errorf("认不到时不能说没有变更：\n%s", out)
	}
	// 名字写对了、命名空间写错了：先给同名的那一个
	out, _ = changesByName(t, namedSnapshot(), "web/deployment/checkout", nil)
	if !strings.Contains(out, "Deployment shop/checkout") || strings.Contains(out, "没有变更") {
		t.Errorf("命名空间写错：\n%s", out)
	}
	// 一个像的都没有
	out, _ = changesByName(t, namedSnapshot(), "shop/deployment/zzzz", nil)
	if !strings.Contains(out, "没有名字相近的") || strings.Contains(out, "没有变更") {
		t.Errorf("没有相近的：\n%s", out)
	}
	// 按这个名字记到过变更（对象删掉了）：照列，同时写明现在没有它
	out, _ = changesByName(t, namedSnapshot(), "shop/deployment/retired", map[string][]model.ChangeItem{"shop/deployment/retired": {rolloutOf("shop/deployment/retired")}})
	if !strings.Contains(out, "集群里现在没有 Deployment shop/retired") || !strings.Contains(out, "改了资源申请或上限") {
		t.Errorf("删掉的对象记到过变更：\n%s", out)
	}
	// 链路里有这个服务、对不上工作负载：说认得服务、认不出工作负载，不说没有这个名字
	out, _ = changesByName(t, namedSnapshot(), "shop/service/ghost", nil)
	if !strings.Contains(out, "对不上") || strings.Contains(out, "没有变更") || strings.Contains(out, "集群里现在没有") {
		t.Errorf("服务对不上工作负载：\n%s", out)
	}
}

// 这一类这一轮没采到：列表是沿用上一轮的或空的，不能说集群里没有
func TestListChanges_NotCollectedIsUnknown(t *testing.T) {
	snap := namedSnapshot()
	snap.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindDeployments}}
	out, _ := changesByName(t, snap, "shop/deployment/fresh", nil)
	if strings.Contains(out, "集群里现在没有") || !strings.Contains(out, "没采到") || strings.Contains(out, "没有变更") {
		t.Errorf("没采到时是不知道：\n%s", out)
	}
}

// 名单命名空间里的工作负载不出现在认到的与最像的里（与点名一个不存在的对象同样回答）；对话藏、MCP 不藏
func TestListChanges_HiddenNamespaceNotNamed(t *testing.T) {
	r := &keyedChangesReader{}
	reg := toolkit.NewRegistry()
	reg.Register(changesTool(r, nil, fakeSnaps{namedSnapshot()}))
	inv := testInvocation()
	inv.Allow, inv.Ceiling, inv.Hidden = allowAll, toolkit.S1Content, testtools.List{Namespaces: []string{"lab"}}
	tool, _ := reg.Lookup("list_changes")
	for _, entity := range []string{"shop/service/probe-svc", "shop/deployment/tool-runner"} {
		out, err := tool.Call(toolkit.WithInvocation(context.Background(), inv), "c1", allowAll, []byte(`{"entity":"`+entity+`"}`))
		if err != nil || strings.Contains(out, "lab") || strings.Contains(out, "Deployment lab/tool-runner") {
			t.Errorf("%s 点出了名单里的对象：%v\n%s", entity, err, out)
		}
	}
}
