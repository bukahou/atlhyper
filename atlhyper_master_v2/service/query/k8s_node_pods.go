package query

import (
	"context"
	"sort"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// GetNodePods 节点详情的 Pod 表：没结束的与已结束的分两组，两组按同一个键从高到低排，没有值的在最后，同值按名字；
// 还没有快照时返回 (nil, nil)。sortKey 由调用方校验（model.ValidNodePodSort）
func (q *K8sQuery) GetNodePods(ctx context.Context, clusterID, nodeName, sortKey string) (*model.NodePods, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}
	var running, finished []cluster.Pod
	for _, p := range snapshot.Pods {
		if p.GetNodeName() != nodeName {
			continue
		}
		if p.IsFinished() {
			finished = append(finished, p)
		} else {
			running = append(running, p)
		}
	}
	return &model.NodePods{Sort: sortKey, Pods: sortedNodePodRows(running, sortKey, nil), Finished: sortedNodePodRows(finished, sortKey, cluster.FindReplacedPods(snapshot))}, nil
}

// sortedNodePodRows 排序用的数与页面上写的数同源：用量取快照的原始读数，占上限取转换后的百分比
func sortedNodePodRows(pods []cluster.Pod, sortKey string, replaced cluster.ReplacedPods) []model.NodePodRow {
	type keyed struct {
		row   model.NodePodRow
		value float64
		has   bool
	}
	list := make([]keyed, len(pods))
	for i := range pods {
		p := &pods[i]
		k := keyed{row: convert.NodePodRow(p, replaced)}
		switch sortKey {
		case model.NodePodSortCPU:
			k.value, k.has = usageValue(p.Status.CPUUsage, model_v3.ParseCPU)
		case model.NodePodSortMemory:
			k.value, k.has = usageValue(p.Status.MemoryUsage, model_v3.ParseMemory)
		case model.NodePodSortCPUPct:
			if v := k.row.CPU.LimitPct; v != nil {
				k.value, k.has = *v, true
			}
		case model.NodePodSortMemoryPct:
			if v := k.row.Memory.LimitPct; v != nil {
				k.value, k.has = *v, true
			}
		}
		list[i] = k
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.has != b.has {
			return a.has
		}
		if a.value != b.value {
			return a.value > b.value
		}
		if a.row.Namespace != b.row.Namespace {
			return a.row.Namespace < b.row.Namespace
		}
		return a.row.Name < b.row.Name
	})
	out := make([]model.NodePodRow, len(list))
	for i := range list {
		out[i] = list[i].row
	}
	return out
}

// usageValue 用量读数换成数；没有读数、或写法认不出时 has 为 false
func usageValue(raw string, parse func(string) (int64, bool)) (value float64, has bool) {
	v, ok := parse(raw)
	return float64(v), ok && raw != ""
}
