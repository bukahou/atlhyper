// atlhyper_master_v2/service/query/k8s.go
// K8s 资源快照查询实现
package query

import (
	"context"
	"sort"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// ==================== 快照查询 ====================

// GetSnapshot 获取集群快照
func (q *K8sQuery) GetSnapshot(ctx context.Context, clusterID string) (*cluster.ClusterSnapshot, error) {
	return q.store.GetSnapshot(clusterID)
}

// GetPods 获取 Pod 列表
func (q *K8sQuery) GetPods(ctx context.Context, clusterID string, opts model.PodQueryOpts) ([]cluster.Pod, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	// 过滤
	result := make([]cluster.Pod, 0)
	for _, pod := range snapshot.Pods {
		if opts.Namespace != "" && pod.GetNamespace() != opts.Namespace {
			continue
		}
		if opts.NodeName != "" && pod.GetNodeName() != opts.NodeName {
			continue
		}
		if opts.Phase != "" && pod.Status.Phase != opts.Phase {
			continue
		}

		result = append(result, pod)
	}

	switch opts.SortBy {
	case model.PodSortMemory:
		sort.SliceStable(result, func(i, j int) bool {
			vi, hasI := usageValue(result[i].Status.MemoryUsage, model_v3.ParseMemory)
			vj, hasJ := usageValue(result[j].Status.MemoryUsage, model_v3.ParseMemory)
			if hasI != hasJ {
				return hasI // 没有读数、认不出的排最后
			}
			return vi > vj
		})
	case model.PodSortAbnormal:
		sort.SliceStable(result, func(i, j int) bool {
			ri, rj := abnormalRank(convert.PodStatusLevel(&result[i])), abnormalRank(convert.PodStatusLevel(&result[j]))
			if ri != rj {
				return ri < rj
			}
			return result[i].Status.Restarts > result[j].Status.Restarts
		})
	}
	// 分页
	if opts.Offset > 0 && opts.Offset < len(result) {
		result = result[opts.Offset:]
	}
	if opts.Limit > 0 && opts.Limit < len(result) {
		result = result[:opts.Limit]
	}

	return result, nil
}

// GetDeployments 获取 Deployment 列表
func (q *K8sQuery) GetDeployments(ctx context.Context, clusterID string, namespace string) ([]cluster.Deployment, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.Deployments, nil
	}

	result := make([]cluster.Deployment, 0)
	for _, d := range snapshot.Deployments {
		if d.GetNamespace() == namespace {
			result = append(result, d)
		}
	}
	return result, nil
}

// GetServices 获取 Service 列表
func (q *K8sQuery) GetServices(ctx context.Context, clusterID string, namespace string) ([]cluster.Service, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	result := make([]cluster.Service, 0, len(snapshot.Services))
	for _, s := range snapshot.Services {
		if namespace == "" || s.GetNamespace() == namespace {
			result = append(result, s)
		}
	}
	return withBackends(snapshot, result), nil
}

// withBackends 补上每个 Service 后面的 Pod（Agent 没带 EndpointSlice 信息时按选择器从快照推出）；改的是副本，不动快照
func withBackends(snap *cluster.ClusterSnapshot, services []cluster.Service) []cluster.Service {
	for i := range services {
		services[i].Backends = serviceresolve.Of(snap).SelectedBackends(&services[i])
	}
	return services
}

// GetIngresses 获取 Ingress 列表
func (q *K8sQuery) GetIngresses(ctx context.Context, clusterID string, namespace string) ([]cluster.Ingress, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.Ingresses, nil
	}

	result := make([]cluster.Ingress, 0)
	for _, i := range snapshot.Ingresses {
		if i.GetNamespace() == namespace {
			result = append(result, i)
		}
	}
	return result, nil
}

// GetConfigMaps 获取 ConfigMap 列表
func (q *K8sQuery) GetConfigMaps(ctx context.Context, clusterID string, namespace string) ([]cluster.ConfigMap, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.ConfigMaps, nil
	}

	result := make([]cluster.ConfigMap, 0)
	for _, c := range snapshot.ConfigMaps {
		if c.Namespace == namespace {
			result = append(result, c)
		}
	}
	return result, nil
}

// GetSecrets 获取 Secret 列表
func (q *K8sQuery) GetSecrets(ctx context.Context, clusterID string, namespace string) ([]cluster.Secret, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.Secrets, nil
	}

	result := make([]cluster.Secret, 0)
	for _, s := range snapshot.Secrets {
		if s.Namespace == namespace {
			result = append(result, s)
		}
	}
	return result, nil
}

// GetNamespaces 获取 Namespace 列表
func (q *K8sQuery) GetNamespaces(ctx context.Context, clusterID string) ([]cluster.Namespace, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}
	return snapshot.Namespaces, nil
}

// GetDaemonSets 获取 DaemonSet 列表
func (q *K8sQuery) GetDaemonSets(ctx context.Context, clusterID string, namespace string) ([]cluster.DaemonSet, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.DaemonSets, nil
	}

	result := make([]cluster.DaemonSet, 0)
	for _, d := range snapshot.DaemonSets {
		if d.GetNamespace() == namespace {
			result = append(result, d)
		}
	}
	return result, nil
}

// GetStatefulSets 获取 StatefulSet 列表
func (q *K8sQuery) GetStatefulSets(ctx context.Context, clusterID string, namespace string) ([]cluster.StatefulSet, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.StatefulSets, nil
	}

	result := make([]cluster.StatefulSet, 0)
	for _, s := range snapshot.StatefulSets {
		if s.GetNamespace() == namespace {
			result = append(result, s)
		}
	}
	return result, nil
}

// GetJobs 获取 Job 列表
func (q *K8sQuery) GetJobs(ctx context.Context, clusterID string, namespace string) ([]cluster.Job, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.Jobs, nil
	}

	result := make([]cluster.Job, 0)
	for _, j := range snapshot.Jobs {
		if j.Namespace == namespace {
			result = append(result, j)
		}
	}
	return result, nil
}

// GetCronJobs 获取 CronJob 列表
func (q *K8sQuery) GetCronJobs(ctx context.Context, clusterID string, namespace string) ([]cluster.CronJob, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.CronJobs, nil
	}

	result := make([]cluster.CronJob, 0)
	for _, c := range snapshot.CronJobs {
		if c.Namespace == namespace {
			result = append(result, c)
		}
	}
	return result, nil
}

// GetPersistentVolumes 获取 PV 列表（集群级，无 namespace）
func (q *K8sQuery) GetPersistentVolumes(ctx context.Context, clusterID string) ([]cluster.PersistentVolume, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}
	return snapshot.PersistentVolumes, nil
}

// GetPersistentVolumeClaims 获取 PVC 列表
func (q *K8sQuery) GetPersistentVolumeClaims(ctx context.Context, clusterID string, namespace string) ([]cluster.PersistentVolumeClaim, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.PersistentVolumeClaims, nil
	}

	result := make([]cluster.PersistentVolumeClaim, 0)
	for _, p := range snapshot.PersistentVolumeClaims {
		if p.Namespace == namespace {
			result = append(result, p)
		}
	}
	return result, nil
}

// GetNetworkPolicies 获取 NetworkPolicy 列表
func (q *K8sQuery) GetNetworkPolicies(ctx context.Context, clusterID string, namespace string) ([]cluster.NetworkPolicy, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.NetworkPolicies, nil
	}

	result := make([]cluster.NetworkPolicy, 0)
	for _, np := range snapshot.NetworkPolicies {
		if np.Namespace == namespace {
			result = append(result, np)
		}
	}
	return result, nil
}

// GetHPAs 快照里的 HPA（namespace 为空 = 全部）
func (q *K8sQuery) GetHPAs(ctx context.Context, clusterID string, namespace string) ([]cluster.HorizontalPodAutoscaler, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}
	return inNamespace(snapshot.HPAs, namespace, func(h cluster.HorizontalPodAutoscaler) string { return h.Namespace }), nil
}

// GetHTTPRoutes 快照里的 HTTPRoute（namespace 为空 = 全部）
func (q *K8sQuery) GetHTTPRoutes(ctx context.Context, clusterID string, namespace string) ([]cluster.HTTPRoute, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}
	return inNamespace(snapshot.HTTPRoutes, namespace, func(r cluster.HTTPRoute) string { return r.Namespace }), nil
}

// GetGateways 快照里的 Gateway（namespace 为空 = 全部）；Agent 没有读权限时为空，这一类采没采到见 cluster.CollectionOf
func (q *K8sQuery) GetGateways(ctx context.Context, clusterID string, namespace string) ([]cluster.Gateway, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}
	return inNamespace(snapshot.Gateways, namespace, func(g cluster.Gateway) string { return g.Namespace }), nil
}

// inNamespace 只留某个命名空间的（namespace 为空 = 全部）；结果不是 nil
func inNamespace[T any](items []T, namespace string, nsOf func(T) string) []T {
	out := make([]T, 0, len(items))
	for _, x := range items {
		if namespace == "" || nsOf(x) == namespace {
			out = append(out, x)
		}
	}
	return out
}

// GetResourceQuotas 获取 ResourceQuota 列表
func (q *K8sQuery) GetResourceQuotas(ctx context.Context, clusterID string, namespace string) ([]cluster.ResourceQuota, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.ResourceQuotas, nil
	}

	result := make([]cluster.ResourceQuota, 0)
	for _, rq := range snapshot.ResourceQuotas {
		if rq.Namespace == namespace {
			result = append(result, rq)
		}
	}
	return result, nil
}

// GetLimitRanges 获取 LimitRange 列表
func (q *K8sQuery) GetLimitRanges(ctx context.Context, clusterID string, namespace string) ([]cluster.LimitRange, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.LimitRanges, nil
	}

	result := make([]cluster.LimitRange, 0)
	for _, lr := range snapshot.LimitRanges {
		if lr.Namespace == namespace {
			result = append(result, lr)
		}
	}
	return result, nil
}

// GetServiceAccounts 获取 ServiceAccount 列表
func (q *K8sQuery) GetServiceAccounts(ctx context.Context, clusterID string, namespace string) ([]cluster.ServiceAccount, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}

	if namespace == "" {
		return snapshot.ServiceAccounts, nil
	}

	result := make([]cluster.ServiceAccount, 0)
	for _, sa := range snapshot.ServiceAccounts {
		if sa.Namespace == namespace {
			result = append(result, sa)
		}
	}
	return result, nil
}

// abnormalRank 「不正常的在前」的档位：出错 0，有问题 1，其余 2
func abnormalRank(level model.StatusLevel) int {
	switch level {
	case model.StatusError:
		return 0
	case model.StatusWarning:
		return 1
	default:
		return 2
	}
}
