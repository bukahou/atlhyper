package serviceresolve

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"

	"AtlHyper/model_v3/cluster"
)

var knownPlacementAt = time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC)

// idleDBSnapshot 链路里的服务 shop/db（环境 prod）跑在 K8s 命名空间 data：K8s Service data/db 选中 StatefulSet db 的 Pod
// （采集器没标 k8s.deployment.name，没有工作负载对应）。服务这会儿闲着：服务清单里没有它，只剩主控记下的见过的服务环境那一行
func idleDBSnapshot(known ...apm.KnownServiceEnv) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		FetchedAt:    knownPlacementAt,
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "data", Name: "db"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "data", Name: "db-0", OwnerKind: "StatefulSet", OwnerName: "db"},
			Labels: map[string]string{"app": "db"}}},
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "data", Name: "db"}, Selector: map[string]string{"app": "db"}}},
		OTel:     &cluster.OTelSnapshot{KnownServiceEnvs: known},
	}
}

func knownRow(ns, env, k8sNs string, lastSeen time.Time) apm.KnownServiceEnv {
	return apm.KnownServiceEnv{Namespace: ns, Name: "db", Environment: env, K8sNamespace: k8sNs, LastSeen: lastSeen}
}

// 服务命名空间（shop）≠ K8s 命名空间（data）、服务闲着、只剩记下的那一行：按行里的 K8s 命名空间认得出落点
func TestKnownPlacement_IdleServiceNamespaceDiffers(t *testing.T) {
	s := idleDBSnapshot(knownRow("shop", "prod", "data", knownPlacementAt.Add(-time.Hour)))
	prod := "prod"
	for label, env := range map[string]*string{"prod": &prod, "不分环境": nil} {
		got := Of(s).ResolveServiceEnv("shop", "db", env)
		if got.K8sNamespace != "data" || got.WorkloadKey() != "StatefulSet/db" || len(got.Pods) != 1 {
			t.Errorf("%s：%+v", label, got)
		}
	}
	if id, ok := Of(s).TracedIdentityOf("data", "db"); !ok || id != (TracedIdentity{Namespace: "shop", Name: "db", Env: "prod"}) {
		t.Errorf("反查：%+v %v", id, ok)
	}
	if names := Of(s).TracedServiceNames(); len(names) != 1 || names["data/db"] != (TracedIdentity{Namespace: "shop", Name: "db", Env: "prod"}) {
		t.Errorf("并实体：%+v", names)
	}
	// 不读记下的落点时（改之前的认法）认不出
	if names := Of(s).TracedServiceNamesWithoutKnownPlacement(); len(names) != 0 {
		t.Errorf("不读记下的落点：%+v", names)
	}
	if s.OTel.KnownServiceEnvs[0].K8sNamespace != "data" {
		t.Error("不读记下的落点那一份不能改到快照本身")
	}
}

// 阳性对照：两种命名空间相同；旧版 Agent 没报 K8s 命名空间（行里为空）；行里的 K8s 命名空间就是服务的命名空间——都与以前一样
func TestKnownPlacement_UnchangedCases(t *testing.T) {
	at := knownPlacementAt.Add(-time.Hour)
	// 两种命名空间相同：本来就按服务的命名空间认得出
	same := idleDBSnapshot(knownRow("data", "prod", "data", at))
	if id, ok := Of(same).TracedIdentityOf("data", "db"); !ok || id != (TracedIdentity{Namespace: "data", Name: "db", Env: "prod"}) {
		t.Errorf("命名空间相同：%+v %v", id, ok)
	}
	if names := Of(same).TracedServiceNames(); len(names) != 0 {
		t.Errorf("命名空间与名字都相同时不并：%+v", names)
	}
	if got := Of(same).ResolveServiceEnv("data", "db", nil); got.K8sNamespace != "data" || got.Basis != BasisName {
		t.Errorf("命名空间相同的落点：%+v", got)
	}
	// 旧版 Agent：行里没有 K8s 命名空间 ⇒ 与以前一样认不出
	legacy := idleDBSnapshot(knownRow("shop", "prod", "", at))
	if id, ok := Of(legacy).TracedIdentityOf("data", "db"); ok {
		t.Errorf("没报 K8s 命名空间的行不当落点：%+v", id)
	}
	if got := Of(legacy).ResolveServiceEnv("shop", "db", nil); got.K8sNamespace != "" {
		t.Errorf("没报 K8s 命名空间：%+v", got)
	}
	// 没有记下的行
	if _, ok := Of(idleDBSnapshot()).TracedIdentityOf("data", "db"); ok {
		t.Error("没有记下的行时认不出")
	}
}

// 记下的落点过了 7 天：不认
func TestKnownPlacement_ExpiredRowIgnored(t *testing.T) {
	s := idleDBSnapshot(knownRow("shop", "prod", "data", knownPlacementAt.Add(-apm.ServiceWorkloadWindow-time.Minute)))
	if id, ok := Of(s).TracedIdentityOf("data", "db"); ok {
		t.Errorf("过期的行不当落点：%+v", id)
	}
	if got := Of(s).ResolveServiceEnv("shop", "db", nil); got.K8sNamespace != "" {
		t.Errorf("过期：%+v", got)
	}
	// 正好 7 天还算
	s.OTel.KnownServiceEnvs[0].LastSeen = knownPlacementAt.Add(-apm.ServiceWorkloadWindow)
	if _, ok := Of(s).TracedIdentityOf("data", "db"); !ok {
		t.Error("7 天以内的照认")
	}
}

// 记下的 K8s 命名空间里对象已经没了：不认到不存在的对象上，与没记下时一样按服务的命名空间认
func TestKnownPlacement_ObjectGone(t *testing.T) {
	s := idleDBSnapshot(knownRow("shop", "prod", "data", knownPlacementAt.Add(-time.Hour)))
	s.StatefulSets, s.Pods, s.Services = nil, nil, nil
	if got := Of(s).ResolveServiceEnv("shop", "db", nil); got.K8sNamespace != "" || got.Workload != "" || got.Pods != nil {
		t.Errorf("对象没了：%+v", got)
	}
	// 服务的命名空间里有同名的对象（例如搬回了 shop）：照以前按服务的命名空间认到它
	s.StatefulSets = []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "db"}}}
	s.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "db-0", OwnerKind: "StatefulSet", OwnerName: "db"}}}
	if got := Of(s).ResolveServiceEnv("shop", "db", nil); got.K8sNamespace != "shop" || got.WorkloadKey() != "StatefulSet/db" {
		t.Errorf("对象搬回服务的命名空间：%+v", got)
	}
}

// 几行：给了环境只认那个环境的行（没有再认不带环境的）；不分环境时几行的 K8s 命名空间不一致不认；
// 服务清单或工作负载对应里有它时照旧按它们认
func TestKnownPlacement_RowsAndPrecedence(t *testing.T) {
	at := knownPlacementAt.Add(-time.Hour)
	s := idleDBSnapshot(knownRow("shop", "prod", "data", at), knownRow("shop", "dev", "data-dev", at))
	prod, dev, canary := "prod", "dev", "canary"
	if got := Of(s).ResolveServiceEnv("shop", "db", &prod); got.K8sNamespace != "data" {
		t.Errorf("prod：%+v", got)
	}
	if got := Of(s).ResolveServiceEnv("shop", "db", &dev); got.K8sNamespace != "" {
		t.Errorf("dev 记的 data-dev 里没有对象：%+v", got)
	}
	if got := Of(s).ResolveServiceEnv("shop", "db", nil); got.K8sNamespace != "" {
		t.Errorf("不分环境时几行不一致不认：%+v", got)
	}
	if got := Of(s).ResolveServiceEnv("shop", "db", &canary); got.K8sNamespace != "" {
		t.Errorf("没有这个环境的行、也没有不带环境的行：%+v", got)
	}
	s.OTel.KnownServiceEnvs = append(s.OTel.KnownServiceEnvs, knownRow("shop", "", "data", at))
	if got := Of(s).ResolveServiceEnv("shop", "db", &canary); got.K8sNamespace != "data" {
		t.Errorf("认不带环境的旧行：%+v", got)
	}

	// 服务清单里有它（有请求）：按清单那一行认，记下的行不掺进来（清单那一行没报 K8s 命名空间时也一样）
	active := idleDBSnapshot(knownRow("shop", "prod", "data", at))
	active.OTel.APMServices = []apm.APMService{{Namespace: "shop", Name: "db", Environment: "prod"}}
	if got := Of(active).ResolveServiceEnv("shop", "db", &prod); got.K8sNamespace != "" {
		t.Errorf("在服务清单里时照旧：%+v", got)
	}
	// 有工作负载对应：照旧按对应认
	mapped := idleDBSnapshot(knownRow("shop", "prod", "data", at))
	mapped.OTel.ServiceWorkloads = []apm.ServiceWorkload{{Namespace: "shop", Service: "db", Environment: "prod", Workload: "db"}}
	if got := Of(mapped).ResolveServiceEnv("shop", "db", &prod); got.K8sNamespace != "" {
		t.Errorf("有工作负载对应时照旧：%+v", got)
	}
}
