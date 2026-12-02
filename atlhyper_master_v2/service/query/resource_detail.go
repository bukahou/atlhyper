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
