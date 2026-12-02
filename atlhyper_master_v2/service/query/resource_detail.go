package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

// latestChanges 每个对象最近一次某种变更的时间（Deployment 抽屉的「上次更新」）
type latestChanges interface {
	LatestChangeAt(ctx context.Context, clusterID, kind string) (map[string]time.Time, error)
}

// ResourceDetailQuery 资源抽屉：单个对象的详情（满足 service.QueryResourceDetail）。
// 对象不在快照里（或还没有快照）时返回 (nil, nil)，由网关分开说
type ResourceDetailQuery struct {
	store   datahub.Store
	changes latestChanges // 可选：nil 时 Deployment 的「上次更新」为空
}

// NewResourceDetailQuery 创建 ResourceDetailQuery
func NewResourceDetailQuery(store datahub.Store, changes latestChanges) *ResourceDetailQuery {
	return &ResourceDetailQuery{store: store, changes: changes}
}

func (q *ResourceDetailQuery) snapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, fmt.Errorf("读快照: %w", err)
	}
	return snap, nil
}

// GetDeploymentDetail Deployment 抽屉
func (q *ResourceDetailQuery) GetDeploymentDetail(ctx context.Context, clusterID, namespace, name string) (*model.DeploymentDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		if d.Summary.Namespace != namespace || d.Summary.Name != name {
			continue
		}
		var updated *time.Time
		if q.changes != nil {
			latest, err := q.changes.LatestChangeAt(ctx, clusterID, changes.KindRollout)
			if err != nil {
				return nil, fmt.Errorf("读最近一次发布: %w", err)
			}
			if t, ok := latest[namespace+"/deployment/"+name]; ok {
				updated = &t
			}
		}
		out := convert.DeploymentDetail(d, snap, updated)
		return &out, nil
	}
	return nil, nil
}

// GetStatefulSetDetail StatefulSet 抽屉
func (q *ResourceDetailQuery) GetStatefulSetDetail(_ context.Context, clusterID, namespace, name string) (*model.StatefulSetDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.StatefulSets {
		if s := &snap.StatefulSets[i]; s.Summary.Namespace == namespace && s.Summary.Name == name {
			out := convert.StatefulSetDetail(s, snap)
			return &out, nil
		}
	}
	return nil, nil
}

// GetDaemonSetDetail DaemonSet 抽屉
func (q *ResourceDetailQuery) GetDaemonSetDetail(_ context.Context, clusterID, namespace, name string) (*model.DaemonSetDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.DaemonSets {
		if d := &snap.DaemonSets[i]; d.Summary.Namespace == namespace && d.Summary.Name == name {
			out := convert.DaemonSetDetail(d, snap)
			return &out, nil
		}
	}
	return nil, nil
}

// GetJobDetail Job 抽屉
func (q *ResourceDetailQuery) GetJobDetail(_ context.Context, clusterID, namespace, name string) (*model.JobDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Jobs {
		if j := &snap.Jobs[i]; j.Namespace == namespace && j.Name == name {
			out := convert.JobDetail(j, snap)
			return &out, nil
		}
	}
	return nil, nil
}

// GetCronJobDetail CronJob 抽屉
func (q *ResourceDetailQuery) GetCronJobDetail(_ context.Context, clusterID, namespace, name string) (*model.CronJobDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.CronJobs {
		if c := &snap.CronJobs[i]; c.Namespace == namespace && c.Name == name {
			out := convert.CronJobDetail(c, snap)
			return &out, nil
		}
	}
	return nil, nil
}

// GetPodDetail Pod 抽屉
func (q *ResourceDetailQuery) GetPodDetail(_ context.Context, clusterID, namespace, name string) (*model.PodDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Pods {
		if p := &snap.Pods[i]; p.Summary.Namespace == namespace && p.Summary.Name == name {
			out := convert.PodDetail(p, snap)
			return &out, nil
		}
	}
	return nil, nil
}

// latestOf 某个对象最近一次某种变更的时间；没接变更记录或没有记录为 nil
func (q *ResourceDetailQuery) latestOf(ctx context.Context, clusterID, kind, entityKey string) (*time.Time, error) {
	if q.changes == nil {
		return nil, nil
	}
	latest, err := q.changes.LatestChangeAt(ctx, clusterID, kind)
	if err != nil {
		return nil, fmt.Errorf("读最近的变更: %w", err)
	}
	if t, ok := latest[entityKey]; ok {
		return &t, nil
	}
	return nil, nil
}

// GetK8sServiceDetail Service 抽屉
func (q *ResourceDetailQuery) GetK8sServiceDetail(_ context.Context, clusterID, namespace, name string) (*model.K8sServiceDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Services {
		if s := &snap.Services[i]; s.Summary.Namespace == namespace && s.Summary.Name == name {
			out := convert.K8sServiceDetail(s, snap)
			return &out, nil
		}
	}
	return nil, nil
}

// GetIngressDetail Ingress 抽屉
func (q *ResourceDetailQuery) GetIngressDetail(_ context.Context, clusterID, namespace, name string) (*model.IngressDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Ingresses {
		if ing := &snap.Ingresses[i]; ing.Summary.Namespace == namespace && ing.Summary.Name == name {
			out := convert.IngressDetail(ing, withBackends(snap, append([]cluster.Service(nil), snap.Services...)))
			return &out, nil
		}
	}
	return nil, nil
}

// GetNetworkPolicyDetail NetworkPolicy 抽屉
func (q *ResourceDetailQuery) GetNetworkPolicyDetail(_ context.Context, clusterID, namespace, name string) (*model.NetworkPolicyDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.NetworkPolicies {
		if p := &snap.NetworkPolicies[i]; p.Namespace == namespace && p.Name == name {
			out := convert.NetworkPolicyDetail(p)
			return &out, nil
		}
	}
	return nil, nil
}

// GetPVDetail PersistentVolume 抽屉（集群级）
func (q *ResourceDetailQuery) GetPVDetail(_ context.Context, clusterID, _, name string) (*model.PVDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.PersistentVolumes {
		if p := &snap.PersistentVolumes[i]; p.Name == name {
			out := convert.PVDetail(p, snap)
			return &out, nil
		}
	}
	return nil, nil
}

// GetPVCDetail PersistentVolumeClaim 抽屉
func (q *ResourceDetailQuery) GetPVCDetail(_ context.Context, clusterID, namespace, name string) (*model.PVCDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.PersistentVolumeClaims {
		if p := &snap.PersistentVolumeClaims[i]; p.Namespace == namespace && p.Name == name {
			out := convert.PVCDetail(p, snap)
			return &out, nil
		}
	}
	return nil, nil
}

// GetConfigMapDetail ConfigMap 抽屉（键与谁在用；内容另走 2 级的读内容接口）
func (q *ResourceDetailQuery) GetConfigMapDetail(ctx context.Context, clusterID, namespace, name string) (*model.ConfigMapDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.ConfigMaps {
		if c := &snap.ConfigMaps[i]; c.Namespace == namespace && c.Name == name {
			last, err := q.latestOf(ctx, clusterID, changes.KindConfigChanged, namespace+"/configmap/"+name)
			if err != nil {
				return nil, err
			}
			out := convert.ConfigMapDetail(c, snap, last)
			return &out, nil
		}
	}
	return nil, nil
}

// GetSecretDetail Secret 抽屉（键与谁在用；内容另走读内容接口）
func (q *ResourceDetailQuery) GetSecretDetail(ctx context.Context, clusterID, namespace, name string) (*model.SecretDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Secrets {
		if s := &snap.Secrets[i]; s.Namespace == namespace && s.Name == name {
			last, err := q.latestOf(ctx, clusterID, changes.KindConfigChanged, namespace+"/secret/"+name)
			if err != nil {
				return nil, err
			}
			out := convert.SecretDetail(s, snap, last)
			return &out, nil
		}
	}
	return nil, nil
}

// GetServiceAccountDetail ServiceAccount 抽屉
func (q *ResourceDetailQuery) GetServiceAccountDetail(_ context.Context, clusterID, namespace, name string) (*model.ServiceAccountDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.ServiceAccounts {
		if s := &snap.ServiceAccounts[i]; s.Namespace == namespace && s.Name == name {
			out := convert.ServiceAccountDetail(s, snap)
			return &out, nil
		}
	}
	return nil, nil
}

// GetResourceQuotaDetail ResourceQuota 抽屉
func (q *ResourceDetailQuery) GetResourceQuotaDetail(_ context.Context, clusterID, namespace, name string) (*model.ResourceQuotaDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.ResourceQuotas {
		if r := &snap.ResourceQuotas[i]; r.Namespace == namespace && r.Name == name {
			out := convert.ResourceQuotaDetail(r)
			return &out, nil
		}
	}
	return nil, nil
}

// GetLimitRangeDetail LimitRange 抽屉
func (q *ResourceDetailQuery) GetLimitRangeDetail(_ context.Context, clusterID, namespace, name string) (*model.LimitRangeDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.LimitRanges {
		if l := &snap.LimitRanges[i]; l.Namespace == namespace && l.Name == name {
			out := convert.LimitRangeDetail(l)
			return &out, nil
		}
	}
	return nil, nil
}

// GetNamespaceDetail Namespace 抽屉（集群级）
func (q *ResourceDetailQuery) GetNamespaceDetail(_ context.Context, clusterID, _, name string) (*model.NamespaceDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Namespaces {
		if n := &snap.Namespaces[i]; n.Summary.Name == name {
			out := convert.NamespaceDetail(n, snap)
			return &out, nil
		}
	}
	return nil, nil
}
