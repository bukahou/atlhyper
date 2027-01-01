// atlhyper_master_v2/gateway/handler/pod.go
// Pod 查询 Handler
package k8s

import (
	"net/http"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3/cluster"
)

// PodHandler Pod Handler
type PodHandler struct {
	svc service.Query
}

// NewPodHandler 创建 PodHandler
func NewPodHandler(svc service.Query) *PodHandler {
	return &PodHandler{svc: svc}
}

// List 获取 Pod 列表
// GET /api/v2/pods?cluster_id=xxx&namespace=xxx&node=xxx&phase=xxx&limit=50&offset=0
func (h *PodHandler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	clusterID := r.URL.Query().Get("cluster_id")
	if clusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "cluster_id is required")
		return
	}
	snap, ok := requireSnapshot(w, r, h.svc, clusterID)
	if !ok {
		return
	}

	// 构建查询选项
	opts := model.PodQueryOpts{
		Namespace: r.URL.Query().Get("namespace"),
		NodeName:  r.URL.Query().Get("node"),
		Phase:     r.URL.Query().Get("phase"),
		SortBy:    r.URL.Query().Get("sort"),
	}
	switch opts.SortBy {
	case "":
		opts.SortBy = model.PodSortAbnormal // 清单默认：不正常的在前
	case model.PodSortMemory, model.PodSortAbnormal:
	default:
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "sort 只支持 memory、abnormal")
		return
	}

	if limit := r.URL.Query().Get("limit"); limit != "" {
		if v, err := strconv.Atoi(limit); err == nil {
			opts.Limit = v
		}
	}
	if offset := r.URL.Query().Get("offset"); offset != "" {
		if v, err := strconv.Atoi(offset); err == nil {
			opts.Offset = v
		}
	}

	pods, err := h.svc.GetPods(r.Context(), clusterID, opts)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询 Pod 失败")
		return
	}

	items := convert.PodItems(pods, cluster.FindReplacedPods(snap))
	writeList(w, snap, cluster.StaleKindPods, items, len(items))
}

// OnNode 节点详情的 Pod 表：没结束的与已结束的分两组，用量与占上限分列
// GET /api/v2/pods/on-node?cluster_id=xxx&node=xxx&sort=memory|memory_pct|cpu|cpu_pct（不给时 memory）
func (h *PodHandler) OnNode(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clusterID, node := q.Get("cluster_id"), q.Get("node")
	if clusterID == "" || node == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "cluster_id 与 node 必填")
		return
	}
	sortKey := q.Get("sort")
	if sortKey == "" {
		sortKey = model.NodePodSortMemory
	}
	if !model.ValidNodePodSort(sortKey) {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "sort 只支持 memory、memory_pct、cpu、cpu_pct")
		return
	}
	snap, ok := requireSnapshot(w, r, h.svc, clusterID)
	if !ok {
		return
	}
	out, err := h.svc.GetNodePods(r.Context(), clusterID, node, sortKey)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询 Pod 失败")
		return
	}
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNoSnapshot, "这个集群还没有上报数据")
		return
	}
	// 与 Pod 列表同一个采集情况（这个节点上的 Pod 就是快照里 Pod 那一类的一部分）
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "获取成功", "data": out, "collection": convert.ListCollectionOf(snap, cluster.StaleKindPods, time.Now())})
}
