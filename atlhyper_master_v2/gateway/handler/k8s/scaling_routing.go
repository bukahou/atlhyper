// HPA 与 HTTPRoute 列表（资源页「工作负载」「网络」两类）
package k8s

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3/cluster"
)

// HPAHandler HPA 列表
type HPAHandler struct{ svc service.Query }

// NewHPAHandler 创建 HPAHandler
func NewHPAHandler(svc service.Query) *HPAHandler { return &HPAHandler{svc: svc} }

// List GET /api/v2/hpas?cluster_id=xxx&namespace=xxx
func (h *HPAHandler) List(w http.ResponseWriter, r *http.Request) {
	listFromSnapshot(w, r, h.svc, "HPA", h.svc.GetHPAs, convert.HPAItems)
}

// HTTPRouteHandler HTTPRoute 列表
type HTTPRouteHandler struct{ svc service.Query }

// NewHTTPRouteHandler 创建 HTTPRouteHandler
func NewHTTPRouteHandler(svc service.Query) *HTTPRouteHandler { return &HTTPRouteHandler{svc: svc} }

// List GET /api/v2/httproutes?cluster_id=xxx&namespace=xxx
func (h *HTTPRouteHandler) List(w http.ResponseWriter, r *http.Request) {
	listFromSnapshot(w, r, h.svc, "HTTPRoute", h.svc.GetHTTPRoutes, convert.HTTPRouteItems)
}

// GatewayHandler Gateway 列表
type GatewayHandler struct{ svc service.Query }

// NewGatewayHandler 创建 GatewayHandler
func NewGatewayHandler(svc service.Query) *GatewayHandler { return &GatewayHandler{svc: svc} }

// List GET /api/v2/gateways?cluster_id=xxx&namespace=xxx：与其余各类列表同一个形状，另带 notCollected（Agent 没有读权限、没采到）
func (h *GatewayHandler) List(w http.ResponseWriter, r *http.Request) {
	notCollected := false
	get := func(ctx context.Context, clusterID, namespace string) ([]cluster.Gateway, error) {
		list, nc, err := h.svc.GetGateways(ctx, clusterID, namespace)
		notCollected = nc
		return list, err
	}
	listFromSnapshotWith(w, r, h.svc, "Gateway", get, convert.GatewayItems, func() map[string]any { return map[string]any{"notCollected": notCollected} })
}

// listFromSnapshot 按命名空间取快照里的一类对象、转成列表项（与其余各类列表同一个响应形状）
func listFromSnapshot[S, I any](w http.ResponseWriter, r *http.Request, svc service.Query, kind string,
	get func(ctx context.Context, clusterID, namespace string) ([]S, error), toItems func([]S) []I) {
	listFromSnapshotWith(w, r, svc, kind, get, toItems, nil)
}

// listFromSnapshotWith 同 listFromSnapshot，extra 给响应多带的字段（取数之后才调）
func listFromSnapshotWith[S, I any](w http.ResponseWriter, r *http.Request, svc service.Query, kind string,
	get func(ctx context.Context, clusterID, namespace string) ([]S, error), toItems func([]S) []I, extra func() map[string]any) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	clusterID := r.URL.Query().Get("cluster_id")
	if clusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "cluster_id is required")
		return
	}
	if !requireSnapshot(w, r, svc, clusterID) {
		return
	}
	list, err := get(r.Context(), clusterID, r.URL.Query().Get("namespace"))
	if err != nil {
		handler.WriteInternalError(w, "查询 "+kind+" 失败", err)
		return
	}
	items := toItems(list)
	body := map[string]any{"message": "获取成功", "data": items, "total": len(items)}
	if extra != nil {
		for k, v := range extra() {
			body[k] = v
		}
	}
	handler.WriteJSON(w, http.StatusOK, body)
}
