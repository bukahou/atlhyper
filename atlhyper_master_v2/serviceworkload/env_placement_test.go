package serviceworkload

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// snapIn 快照：这些 Deployment（「K8s 命名空间/名字」）在，Agent 带着这些对应
func snapIn(deployments [][2]string, rows ...apm.ServiceWorkload) *cluster.ClusterSnapshot {
	s := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{ServiceWorkloads: rows}}
	for _, d := range deployments {
		s.Deployments = append(s.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: d[0], Name: d[1]}})
	}
	return s
}

func envRow(env, k8sNs string, lastSeen time.Time) apm.ServiceWorkload {
	return apm.ServiceWorkload{Namespace: "shop", Service: "checkout", Environment: env, K8sNamespace: k8sNs, Workload: "checkout", LastSeen: lastSeen}
}

// 同名服务在两个环境：各对到自己 K8s 命名空间里的 Deployment，Agent 忘了以后照样补；写库、重启读回后还是两行
func TestEnrich_SameNameTwoEnvironmentsOwnPlacement(t *testing.T) {
	r := openRepo(t)
	m := newTestMemory(r)
	deps := [][2]string{{"shop-dev", "checkout"}, {"shop-prod", "checkout"}}
	m.EnrichSnapshot("c1", snapIn(deps, envRow("dev", "shop-dev", t0), envRow("prod", "shop-prod", t0)))

	m.clock = t0.Add(8 * 24 * time.Hour)
	later := snapIn(deps)
	m.EnrichSnapshot("c1", later)
	byEnv := map[string]string{}
	for _, w := range later.OTel.ServiceWorkloads {
		byEnv[w.Environment] = w.K8sNamespace + "/" + w.Workload
	}
	if len(byEnv) != 2 || byEnv["dev"] != "shop-dev/checkout" || byEnv["prod"] != "shop-prod/checkout" {
		t.Fatalf("两个环境各自的落点：%+v", later.OTel.ServiceWorkloads)
	}
	if err := m.flush(context.Background()); err != nil {
		t.Fatal(err)
	}

	restarted := newTestMemory(r)
	restarted.clock = m.clock
	restarted.Start(context.Background())
	defer restarted.Stop()
	again := snapIn(deps)
	restarted.EnrichSnapshot("c1", again)
	if len(again.OTel.ServiceWorkloads) != 2 {
		t.Errorf("重启读回后还是两行：%+v", again.OTel.ServiceWorkloads)
	}
}

// 主控重启后，见过的服务环境还在（从库里读回）；7 天没见过的不读回
func TestKnownEnvs_SurviveRestart(t *testing.T) {
	r := openRepo(t)
	m := newTestMemory(r)
	s := snapIn(nil)
	s.OTel.APMServices = []apm.APMService{
		{Namespace: "shop", Name: "checkout", Environment: "prod", K8sNamespace: "shop-prod"},
		{Namespace: "shop", Name: "old", Environment: "dev", K8sNamespace: "shop-dev"},
	}
	m.EnrichSnapshot("c1", s)
	m.clock = t0.Add(time.Minute)
	if err := m.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	// old 之后又见过一次（只在内存里，没到写库的间隔）——重启后按库里记的时刻算
	restarted := newTestMemory(r)
	restarted.clock = t0.Add(3 * 24 * time.Hour)
	restarted.Start(context.Background())
	defer restarted.Stop()
	idle := snapIn(nil)
	restarted.EnrichSnapshot("c1", idle)
	found := map[string]apm.KnownServiceEnv{}
	for _, k := range idle.OTel.KnownServiceEnvs {
		found[k.Name] = k
	}
	if k, ok := found["checkout"]; !ok || k.Environment != "prod" || k.K8sNamespace != "shop-prod" || !k.LastSeen.Equal(t0) {
		t.Fatalf("重启后见过的服务环境还在：%+v", idle.OTel.KnownServiceEnvs)
	}

	expired := newTestMemory(r)
	expired.clock = t0.Add(8 * 24 * time.Hour)
	expired.Start(context.Background())
	defer expired.Stop()
	gone := snapIn(nil)
	expired.EnrichSnapshot("c1", gone)
	if len(gone.OTel.KnownServiceEnvs) != 0 {
		t.Errorf("7 天没见过的不读回：%+v", gone.OTel.KnownServiceEnvs)
	}
}
