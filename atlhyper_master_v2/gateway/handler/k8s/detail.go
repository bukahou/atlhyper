package k8s

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
)

// detailFunc 读一个对象的详情；不在快照里时返回 (nil, nil)
type detailFunc[T any] func(ctx context.Context, clusterID, namespace, name string) (*T, error)

// DetailHandler 资源抽屉的详情接口（各类共用）：GET /api/v2/{kind}/detail?cluster_id=&namespace=&name=
// 集群级的类（namespaced = false）不要 namespace。还没有快照 404 no_snapshot；对象不在快照里 404 not_found
func DetailHandler[T any](svc snapshotReader, namespaced bool, read detailFunc[T]) http.HandlerFunc {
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
		if _, ok := requireSnapshot(w, r, svc, clusterID); !ok {
			return
		}
		out, err := read(r.Context(), clusterID, namespace, name)
		if err != nil {
			handler.WriteInternalError(w, "读详情失败", err)
			return
		}
		if out == nil {
			handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "集群里已经没有这个对象")
			return
		}
		handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "获取成功", "data": out})
	}
}
