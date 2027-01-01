package k8s

import (
	"context"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

// detailFunc 读一个对象的详情；不在快照里时返回 (nil, nil)
type detailFunc[T any] func(ctx context.Context, clusterID, namespace, name string) (*T, error)

// detailNotCollected 对象不在快照里、而这一类这一轮没采到时的 404 响应（规格 DetailNotCollected）：带这一类的采集情况
type detailNotCollected struct {
	handler.ViewError
	Collection model.ListCollection `json:"collection"`
}

// DetailHandler 资源抽屉的详情接口（各类共用）：GET /api/v2/{kind}/detail?cluster_id=&namespace=&name=
// 集群级的类（namespaced = false）不要 namespace；staleKind 是这一类在快照里的采集器类别名（cluster.StaleKind*）。
//   - 还没有快照：404 no_snapshot
//   - 对象在：200，带这一类这一轮的采集情况（collection，与列表同一个函数给；沿用上次时详情是那一次采到的）
//   - 对象不在、这一类这一轮采到：404 not_found（集群里没有了）
//   - 对象不在、这一类这一轮没采到（沿用的上一轮里也没有，或已留空）：404 not_collected + collection，不能说对象不在了
func DetailHandler[T any](svc snapshotReader, namespaced bool, staleKind string, read detailFunc[T]) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		clusterID, namespace, name := handler.ClusterIDFromQuery(r), q.Get("namespace"), q.Get("name")
		if clusterID == "" || name == "" || (namespaced && namespace == "") {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "要给 cluster_id、name（命名空间里的对象还要 namespace）")
			return
		}
		if !namespaced {
			namespace = ""
		}
		snap, ok := requireSnapshot(w, r, svc, clusterID)
		if !ok {
			return
		}
		collection := convert.ListCollectionOf(snap, staleKind, time.Now())
		out, err := read(r.Context(), clusterID, namespace, name)
		if err != nil {
			handler.WriteInternalError(w, "读详情失败", err)
			return
		}
		if out == nil {
			if collection.State != cluster.CollectionCollected {
				handler.WriteJSON(w, http.StatusNotFound, detailNotCollected{
					ViewError:  handler.ViewError{Error: "这一类这一轮没采到，不能确定对象还在不在", Code: handler.CodeNotCollected},
					Collection: collection,
				})
				return
			}
			handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "集群里已经没有这个对象")
			return
		}
		handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "获取成功", "data": out, "collection": collection})
	}
}
