// K8s 资源快照查询实现
package resources

import (
	"context"
	"sort"

	"AtlHyper/atlhyper_master/api/convert"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

// K8sQuery K8s 资源快照查询（满足 service.QueryK8s）
type K8sQuery struct {
	store datahub.Store
}

// NewK8sQuery 创建 K8sQuery
func NewK8sQuery(store datahub.Store) *K8sQuery {
	return &K8sQuery{store: store}
}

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
			vi, hasI := usageValue(result[i].Status.MemoryUsage, kube.ParseMemory)
			vj, hasJ := usageValue(result[j].Status.MemoryUsage, kube.ParseMemory)
			if hasI != hasJ {
				return hasI // 没有读数、认不出的排最后
			}
			return vi > vj
		})
	case model.PodSortAbnormal:
		replaced := cluster.FindReplacedPods(snapshot)
		sort.SliceStable(result, func(i, j int) bool {
			ri, rj := convert.PodShownRank(&result[i], replaced), convert.PodShownRank(&result[j], replaced)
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
