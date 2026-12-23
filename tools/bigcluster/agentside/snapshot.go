// Package agentside 把造出来的 K8s 对象按 Agent 的转换规则拼成一份快照：主控的基准测试与守护测试用，不用起 Agent。
package agentside

import (
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"

	k8srepo "AtlHyper/atlhyper_agent_v2/repository/k8s"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/tools/bigcluster/world"
)

func convertAll[K, M any](in []*K, convert func(*K) M) []M {
	out := make([]M, len(in))
	for i, item := range in {
		out[i] = convert(item)
	}
	return out
}

// Snapshot 这个集群现在的快照（不带遥测）；seq 从 1 起，每份加 1
func Snapshot(w *world.World, clusterID string, seq uint64, now time.Time) *cluster.ClusterSnapshot {
	namespaces, quotas, ranges, policies := w.NamespaceObjects()
	configs, secrets, accounts := w.ConfigObjects()
	services, slices, ingresses := w.Traffic()
	volumes, claims := w.Volumes()
	cronJobs, jobs := w.CronJobs()
	pods := make([]cluster.Pod, w.PodCount())
	for i := range pods {
		pods[i] = k8srepo.ConvertPod(w.Pod(i))
	}
	snap := &cluster.ClusterSnapshot{ClusterID: clusterID, FetchedAt: now, AgentRunID: "bigcluster", SnapshotSeq: seq, Telemetry: cluster.TelemetryClickHouse,
		Pods: pods, Nodes: convertAll[corev1.Node](w.Nodes(), k8srepo.ConvertNode),
		Deployments: convertAll[appsv1.Deployment](w.Deployments(), k8srepo.ConvertDeployment), ReplicaSets: convertAll[appsv1.ReplicaSet](w.ReplicaSets(), k8srepo.ConvertReplicaSet),
		StatefulSets: convertAll[appsv1.StatefulSet](w.StatefulSets(), k8srepo.ConvertStatefulSet), DaemonSets: convertAll[appsv1.DaemonSet](w.DaemonSets(), k8srepo.ConvertDaemonSet),
		Services: convertAll(services, k8srepo.ConvertService), Ingresses: convertAll(ingresses, k8srepo.ConvertIngress),
		ConfigMaps: convertAll(configs, k8srepo.ConvertConfigMap), Secrets: convertAll(secrets, k8srepo.ConvertSecret), ServiceAccounts: convertAll(accounts, k8srepo.ConvertServiceAccount),
		Namespaces: convertAll(namespaces, k8srepo.ConvertNamespace), ResourceQuotas: convertAll(quotas, k8srepo.ConvertResourceQuota), LimitRanges: convertAll(ranges, k8srepo.ConvertLimitRange), NetworkPolicies: convertAll(policies, k8srepo.ConvertNetworkPolicy),
		Events: convertAll(w.Events(), k8srepo.ConvertEvent), Jobs: convertAll(jobs, k8srepo.ConvertJob), CronJobs: convertAll(cronJobs, k8srepo.ConvertCronJob),
		PersistentVolumes: convertAll(volumes, k8srepo.ConvertPersistentVolume), PersistentVolumeClaims: convertAll(claims, k8srepo.ConvertPersistentVolumeClaim), HPAs: convertAll(w.HPAs(), k8srepo.ConvertHPA),
	}
	endpoints := make([]discoveryv1.EndpointSlice, len(slices))
	for i, s := range slices {
		endpoints[i] = *s
	}
	k8srepo.AttachBackends(snap.Services, endpoints)
	snap.Routes = cluster.HostRoutesFrom(cluster.IngressHostBackends(snap.Ingresses))
	snap.Summary = snap.GenerateSummary()
	return snap
}
