package k8s

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/model_v3/cluster"
)

type snapshotReader interface {
	GetSnapshot(ctx context.Context, clusterID string) (*cluster.ClusterSnapshot, error)
}

// requireSnapshot 集群还没上报快照时写 404 + no_snapshot 并返回 false（清单不能把「还没有数据」说成「这一类没有对象」）
func requireSnapshot(w http.ResponseWriter, r *http.Request, svc snapshotReader, clusterID string) bool {
	snap, err := svc.GetSnapshot(r.Context(), clusterID)
	if err != nil {
		handler.WriteInternalError(w, "读快照失败", err)
		return false
	}
	if snap == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNoSnapshot, "这个集群还没有上报数据")
		return false
	}
	return true
}
