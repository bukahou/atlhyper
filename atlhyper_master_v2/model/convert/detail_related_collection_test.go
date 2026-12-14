package convert

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// 详情里一节关联资源（工作负载的 Pod、CronJob 的运行记录、Service 后面的 Pod、「谁在用」）这一轮采没采到：
// 与列表同一个判断（CollectionOf），那几类里最差的那一类说了算

var relatedFetched = time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)

// relatedNow 快照刚取不久（不算 Agent 太久没上报）
var relatedNow = relatedFetched.Add(10 * time.Second)

func withStale(snap *cluster.ClusterSnapshot, kinds ...cluster.StaleKind) *cluster.ClusterSnapshot {
	snap.FetchedAt = relatedFetched
	snap.StaleKinds = append(snap.StaleKinds, kinds...)
	return snap
}

func stamped(t time.Time) *string {
	s := t.UTC().Format(time.RFC3339)
	return &s
}

func wantCollection(t *testing.T, what string, got model.ListCollection, state string, last *string) {
	t.Helper()
	if got.State != state || (last == nil) != (got.LastSuccessAt == nil) || (last != nil && *last != *got.LastSuccessAt) {
		gotLast := "null"
		if got.LastSuccessAt != nil {
			gotLast = *got.LastSuccessAt
		}
		wantLast := "null"
		if last != nil {
			wantLast = *last
		}
		t.Errorf("%s：%s / %s，要 %s / %s", what, got.State, gotLast, state, wantLast)
	}
}

func relatedDeployment() *cluster.Deployment {
	return &cluster.Deployment{Summary: cluster.DeploymentSummary{Name: "api", Namespace: "shop"}, Template: cluster.PodTemplate{Labels: map[string]string{"app": "api"}}}
}

func TestDetailRelated_PodsNotCollected(t *testing.T) {
	podsLast := relatedFetched.Add(-7 * time.Minute)
	notCollected := cluster.StaleKind{Kind: cluster.StaleKindPods, LastSuccessAt: podsLast, Unavailable: true}

	// Pod 那一类这一轮没采到（已留空）：Pod 那一节是「没采到」，⛔ 不是「采到了、没有」
	snap := withStale(&cluster.ClusterSnapshot{ReplicaSets: detailSnap().ReplicaSets}, notCollected)
	dep := DeploymentDetail(relatedDeployment(), snap, nil, relatedNow)
	if len(dep.Pods) != 0 {
		t.Fatalf("Pod 留空时列表应为空：%+v", dep.Pods)
	}
	wantCollection(t, "Deployment 的 Pod", dep.PodsCollection, cluster.CollectionNotCollected, stamped(podsLast))

	sts := StatefulSetDetail(&cluster.StatefulSet{Summary: cluster.StatefulSetSummary{Name: "db", Namespace: "shop"}}, snap, relatedNow)
	wantCollection(t, "StatefulSet 的 Pod", sts.PodsCollection, cluster.CollectionNotCollected, stamped(podsLast))
	ds := DaemonSetDetail(&cluster.DaemonSet{Summary: cluster.DaemonSetSummary{Name: "agent", Namespace: "shop"}}, snap, relatedNow)
	wantCollection(t, "DaemonSet 的 Pod", ds.PodsCollection, cluster.CollectionNotCollected, stamped(podsLast))
	job := JobDetail(&cluster.Job{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "once"}}, snap, relatedNow)
	wantCollection(t, "Job 的 Pod", job.PodsCollection, cluster.CollectionNotCollected, stamped(podsLast))

	// 挂着申领的 Pod、Service 后面的 Pod（没有 EndpointSlice 时按选择器从 Pod 找）同样看 Pod 那一类
	pvc := PVCDetail(&cluster.PersistentVolumeClaim{CommonMeta: model_v3.CommonMeta{Name: "db-data", Namespace: "shop"}}, snap, relatedNow)
	wantCollection(t, "PVC 谁在用", pvc.UsedByCollection, cluster.CollectionNotCollected, stamped(podsLast))
	pv := PVDetail(&cluster.PersistentVolume{CommonMeta: model_v3.CommonMeta{Name: "pv-1"}, ClaimRefName: "db-data", ClaimRefNS: "shop"}, snap, relatedNow)
	wantCollection(t, "PV 谁在用", pv.UsedByCollection, cluster.CollectionNotCollected, stamped(podsLast))
	svc := K8sServiceDetail(&cluster.Service{Summary: cluster.ServiceSummary{Name: "api", Namespace: "shop"}, Selector: map[string]string{"app": "api"}}, snap, relatedNow)
	wantCollection(t, "Service 后面的 Pod（从 Pod 找）", svc.BackendsCollection, cluster.CollectionNotCollected, stamped(podsLast))
}

// 对照：采到了且确实没有时仍是「采到」（页面照旧说「现在没有」）
func TestDetailRelated_CollectedAndEmpty(t *testing.T) {
	snap := withStale(&cluster.ClusterSnapshot{})
	dep := DeploymentDetail(relatedDeployment(), snap, nil, relatedNow)
	if len(dep.Pods) != 0 {
		t.Fatalf("没有 Pod：%+v", dep.Pods)
	}
	wantCollection(t, "Deployment 的 Pod", dep.PodsCollection, cluster.CollectionCollected, stamped(relatedFetched))
	cj := CronJobDetail(&cluster.CronJob{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "sync"}, Schedule: "30 13 * * *"}, snap, relatedNow)
	wantCollection(t, "CronJob 的运行记录", cj.RunsCollection, cluster.CollectionCollected, stamped(relatedFetched))
	cm := ConfigMapDetail(&cluster.ConfigMap{CommonMeta: model_v3.CommonMeta{Name: "app-config", Namespace: "shop"}}, snap, nil, relatedNow)
	wantCollection(t, "ConfigMap 谁在用", cm.UsedByCollection, cluster.CollectionCollected, stamped(relatedFetched))
	pv := PVDetail(&cluster.PersistentVolume{CommonMeta: model_v3.CommonMeta{Name: "pv-free"}}, snap, relatedNow)
	wantCollection(t, "没绑定的 PV", pv.UsedByCollection, cluster.CollectionCollected, stamped(relatedFetched))
}

// 旧版 Agent（不带 StaleKinds、也没有取快照的时刻）：各节按采到算，列表与改版前一样
func TestDetailRelated_OldAgentSnapshot(t *testing.T) {
	snap := detailSnap()
	dep := DeploymentDetail(relatedDeployment(), snap, nil, relatedNow)
	if len(dep.Pods) != 2 || len(dep.Services) != 1 {
		t.Errorf("列表应与改版前一样：%+v %+v", dep.Pods, dep.Services)
	}
	wantCollection(t, "旧 Agent 的 Pod", dep.PodsCollection, cluster.CollectionCollected, nil)
	cj := CronJobDetail(&cluster.CronJob{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "sync"}, Schedule: "30 13 * * *"}, snap, relatedNow)
	if len(cj.Runs) != 4 {
		t.Errorf("运行记录应与改版前一样：%+v", cj.Runs)
	}
	wantCollection(t, "旧 Agent 的运行记录", cj.RunsCollection, cluster.CollectionCollected, nil)
}

// 一节由几类数出来时取最差的：Deployment 的 Pod 经 ReplicaSet 找；「谁在用」看四类工作负载（Secret 还看 ServiceAccount 与 Ingress）
func TestDetailRelated_WorstOfSeveralKinds(t *testing.T) {
	rsLast := relatedFetched.Add(-3 * time.Minute)
	snap := withStale(&cluster.ClusterSnapshot{}, cluster.StaleKind{Kind: cluster.StaleKindReplicaSets, LastSuccessAt: rsLast})
	dep := DeploymentDetail(relatedDeployment(), snap, nil, relatedNow)
	wantCollection(t, "ReplicaSet 沿用上次", dep.PodsCollection, cluster.CollectionReused, stamped(rsLast))
	sts := StatefulSetDetail(&cluster.StatefulSet{Summary: cluster.StatefulSetSummary{Name: "db", Namespace: "shop"}}, snap, relatedNow)
	wantCollection(t, "StatefulSet 不经 ReplicaSet", sts.PodsCollection, cluster.CollectionCollected, stamped(relatedFetched))

	older, newer := relatedFetched.Add(-9*time.Minute), relatedFetched.Add(-2*time.Minute)
	snap = withStale(&cluster.ClusterSnapshot{},
		cluster.StaleKind{Kind: cluster.StaleKindStatefulSets, LastSuccessAt: newer},
		cluster.StaleKind{Kind: cluster.StaleKindCronJobs, LastSuccessAt: older},
	)
	cm := ConfigMapDetail(&cluster.ConfigMap{CommonMeta: model_v3.CommonMeta{Name: "c", Namespace: "shop"}}, snap, nil, relatedNow)
	wantCollection(t, "两类沿用、取更早的那次", cm.UsedByCollection, cluster.CollectionReused, stamped(older))
	sa := ServiceAccountDetail(&cluster.ServiceAccount{Name: "default", Namespace: "shop"}, snap, relatedNow)
	wantCollection(t, "ServiceAccount 谁在用", sa.UsedByCollection, cluster.CollectionReused, stamped(older))

	ingLast := relatedFetched.Add(-30 * time.Minute)
	snap.StaleKinds = append(snap.StaleKinds, cluster.StaleKind{Kind: cluster.StaleKindIngresses, LastSuccessAt: ingLast, Unavailable: true})
	sec := SecretDetail(&cluster.Secret{CommonMeta: model_v3.CommonMeta{Name: "s", Namespace: "shop"}}, snap, nil, relatedNow)
	wantCollection(t, "Secret：Ingress 没采到比沿用更差", sec.UsedByCollection, cluster.CollectionNotCollected, stamped(ingLast))
	cm = ConfigMapDetail(&cluster.ConfigMap{CommonMeta: model_v3.CommonMeta{Name: "c", Namespace: "shop"}}, snap, nil, relatedNow)
	wantCollection(t, "ConfigMap 不看 Ingress", cm.UsedByCollection, cluster.CollectionReused, stamped(older))

	// CronJob 的运行记录看 Job 那一类
	jobsLast := relatedFetched.Add(-4 * time.Minute)
	snap = withStale(&cluster.ClusterSnapshot{}, cluster.StaleKind{Kind: cluster.StaleKindJobs, LastSuccessAt: jobsLast, Unavailable: true})
	cj := CronJobDetail(&cluster.CronJob{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "sync"}, Schedule: "30 13 * * *"}, snap, relatedNow)
	wantCollection(t, "CronJob 的运行记录", cj.RunsCollection, cluster.CollectionNotCollected, stamped(jobsLast))
}

// Service 后面的 Pod 来自 EndpointSlice（随 Service 那一类采）时看 Service 那一类，Pod 那一类没采到不影响
func TestDetailRelated_ServiceBackendsFromSlices(t *testing.T) {
	svcLast := relatedFetched.Add(-5 * time.Minute)
	snap := withStale(&cluster.ClusterSnapshot{},
		cluster.StaleKind{Kind: cluster.StaleKindPods, Unavailable: true},
		cluster.StaleKind{Kind: cluster.StaleKindServices, LastSuccessAt: svcLast},
	)
	svc := &cluster.Service{Summary: cluster.ServiceSummary{Name: "api", Namespace: "shop"}, Selector: map[string]string{"app": "api"},
		Backends: &cluster.ServiceBackends{Endpoints: []cluster.BackendEndpoint{{Address: "10.0.0.1", Ready: true}}}}
	got := K8sServiceDetail(svc, snap, relatedNow)
	if len(got.Backends) != 1 {
		t.Fatalf("后端：%+v", got.Backends)
	}
	wantCollection(t, "EndpointSlice 的后端", got.BackendsCollection, cluster.CollectionReused, stamped(svcLast))
}

// Agent 太久没上报：各节都是沿用、原因 agent_silent（与列表一致）
func TestDetailRelated_AgentSilent(t *testing.T) {
	snap := withStale(&cluster.ClusterSnapshot{})
	late := relatedFetched.Add(cluster.SnapshotStaleAfter + time.Minute)
	dep := DeploymentDetail(relatedDeployment(), snap, nil, late)
	wantCollection(t, "Agent 太久没上报", dep.PodsCollection, cluster.CollectionReused, stamped(relatedFetched))
	if dep.PodsCollection.Reason == nil || *dep.PodsCollection.Reason != cluster.CollectionReasonAgentSilent {
		t.Errorf("原因：%v", dep.PodsCollection.Reason)
	}
}
