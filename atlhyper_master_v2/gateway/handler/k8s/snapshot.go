package k8s

import (
	"context"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

type snapshotReader interface {
	GetSnapshot(ctx context.Context, clusterID string) (*cluster.ClusterSnapshot, error)
}

// requireSnapshot 集群还没上报快照时写 404 + no_snapshot 并返回 false（清单不能把「还没有数据」说成「这一类没有对象」）；
// 有快照时返回它（列表据它说这一类这一轮采没采到）
func requireSnapshot(w http.ResponseWriter, r *http.Request, svc snapshotReader, clusterID string) (*cluster.ClusterSnapshot, bool) {
	snap, err := svc.GetSnapshot(r.Context(), clusterID)
	if err != nil {
		handler.WriteInternalError(w, "读快照失败", err)
		return nil, false
	}
	if snap == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNoSnapshot, "这个集群还没有上报数据")
		return nil, false
	}
	return snap, true
}

// writeList 资源列表的统一响应：data（不正常的在前）、total 与这一类这一轮的采集情况（collection，各类同一个函数给）。
// staleKind 是这一类在快照里的采集器类别名（cluster.StaleKind*）
func writeList(w http.ResponseWriter, snap *cluster.ClusterSnapshot, staleKind string, items any, total int) {
	convert.TroubledFirst(items)
	handler.WriteJSON(w, http.StatusOK, listResponse(snap, staleKind, items, total))
}

// listResponse 资源列表响应体（writeList 写的那一份）；要另加字段的列表在它上面加
func listResponse(snap *cluster.ClusterSnapshot, staleKind string, items any, total int) map[string]any {
	return map[string]any{
		"message":    "获取成功",
		"data":       items,
		"total":      total,
		"collection": convert.ListCollectionOf(snap, staleKind, time.Now()),
	}
}
