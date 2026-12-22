package baseline

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// rolloutSnapshot Deployment shop/api 滚动中：旧 ReplicaSet（版本 1，已缩到 0）的 Pod 正在终止，新 ReplicaSet（版本 2）的 Pod 刚起来；
// StatefulSet data/db 滚动中：db-1 还是旧版本、db-0 已换成新版本；两边的 Pod 都没就绪
func rolloutSnapshot() *cluster.ClusterSnapshot {
	notReady := func(ns, name, phase, ownerKind, owner string, labels map[string]string) cluster.Pod {
		p := makePod(ns, name, phase, 0, makeContainer("app", "running", "", false, 0, ""))
		p.Summary.OwnerKind, p.Summary.OwnerName, p.Labels = ownerKind, owner, labels
		return p
	}
	rs := func(name, revision string, replicas int32) cluster.ReplicaSet {
		return cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: name, OwnerKind: "Deployment", OwnerName: "api"}, Revision: revision, Replicas: replicas}
	}
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "api", Replicas: 1, Updated: 1}}},
		ReplicaSets: []cluster.ReplicaSet{rs("api-old", "1", 0), rs("api-new", "2", 1)},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "data", Name: "db"},
			Status: cluster.StatefulSetStatus{CurrentRevision: "db-a", UpdateRevision: "db-b"}}},
		Pods: []cluster.Pod{
			notReady("shop", "api-old-x", "Failed", "ReplicaSet", "api-old", nil),
			notReady("shop", "api-new-y", "Running", "ReplicaSet", "api-new", nil),
			notReady("data", "db-0", "Running", "StatefulSet", "db", map[string]string{cluster.StatefulSetRevisionLabel: "db-b"}),
			notReady("data", "db-1", "Running", "StatefulSet", "db", map[string]string{cluster.StatefulSetRevisionLabel: "db-a"}),
		},
	}
}

// 滚动更新中被替换的 Pod 不计「没就绪」「没在运行」（重启次数照记）；新版本的 Pod 照计
func TestExtractPodMetrics_RolloutReplacedPodsNotCounted(t *testing.T) {
	points := extractPodMetrics(rolloutSnapshot())
	for _, key := range []string{"shop/pod/api-old-x", "data/pod/db-1"} {
		m := indexPoints(points, key)
		if _, ok := m["not_ready_containers"]; ok {
			t.Errorf("%s 是被替换的：不计没就绪 %v", key, m)
		}
		if _, ok := m["is_running"]; ok {
			t.Errorf("%s 是被替换的：不计没在运行 %v", key, m)
		}
		if _, ok := m["restart_count"]; !ok {
			t.Errorf("%s 的重启次数照记 %v", key, m)
		}
	}
	for _, key := range []string{"shop/pod/api-new-y", "data/pod/db-0"} {
		assertMetric(t, indexPoints(points, key), "not_ready_containers", 1)
	}
}

// 确定性异常里的「没就绪」与 Deployment 不可用比例同样不算被替换的 Pod
func TestExtractDeterministic_RolloutReplacedPodsNotReadyIgnored(t *testing.T) {
	got := map[string]bool{}
	for _, r := range ExtractDeterministicAnomalies(rolloutSnapshot()) {
		got[r.EntityKey+"|"+r.MetricName] = true
	}
	for _, key := range []string{"shop/pod/api-old-x", "data/pod/db-1"} {
		if got[key+"|container_anomaly"] || got[key+"|deployment_impact"] {
			t.Errorf("%s 是被替换的：不报没就绪 %v", key, got)
		}
	}
	for _, key := range []string{"shop/pod/api-new-y", "data/pod/db-0"} {
		if !got[key+"|container_anomaly"] {
			t.Errorf("%s 是新版本的：照报没就绪 %v", key, got)
		}
	}
}

// 滚完了（StatefulSet 的两个版本号相同）、或认不出版本（ReplicaSet 没有版本号，旧版 Agent）时照旧计
func TestReplacedPods_OnlyWhenRevisionsTellSo(t *testing.T) {
	snap := rolloutSnapshot()
	snap.StatefulSets[0].Status.CurrentRevision = "db-b"
	for i := range snap.ReplicaSets {
		snap.ReplicaSets[i].Revision = ""
	}
	if got := replacedPods(snap); len(got) != 0 {
		t.Errorf("不该认出被替换的 Pod：%v", got)
	}
	snap.StatefulSets[0].Spec.UpdateStrategy = &cluster.UpdateStrategy{Type: "OnDelete"}
	snap.StatefulSets[0].Status.CurrentRevision = "db-a"
	if got := replacedPods(snap); len(got) != 0 {
		t.Errorf("OnDelete 的 StatefulSet 不会自己换 Pod，旧版本的 Pod 照计：%v", got)
	}
}

// 只说明「没有可用副本」的信号，与说得出为什么坏的分开：后一类在发布期间出现也是正常故障
func TestOnlyUnavailable(t *testing.T) {
	for _, c := range []struct {
		metric, reason string
		want           bool
	}{
		{"is_running", "", true}, {"not_ready_containers", "", true}, {"deployment_impact", "", true},
		{"container_anomaly", "NotReady", true}, {"container_anomaly", aiops.ReasonPodTerminating, true},
		{"container_anomaly", "OOMKilled", false}, {"container_anomaly", "CrashLoopBackOff", false}, {"container_anomaly", "ImagePullBackOff", false},
		{"restart_count", "", false}, {"apm_error_rate", "", false}, {"memory_usage", "", false},
	} {
		if got := OnlyUnavailable(c.metric, c.reason); got != c.want {
			t.Errorf("%s %s：%v", c.metric, c.reason, got)
		}
	}
}
