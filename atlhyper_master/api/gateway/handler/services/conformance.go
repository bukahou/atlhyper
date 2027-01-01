package services

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/onboard/conformance"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// conformanceReader 只用这几个方法（service.Query 满足）
type conformanceReader interface {
	GetOTelSnapshot(ctx context.Context, clusterID string) (*cluster.OTelSnapshot, error)
	GetServiceConformance(ctx context.Context, clusterID, namespace, name string, env *string, canSeeNames bool) (*model.ConformanceView, error)
	ListConformance(ctx context.Context, clusterID string, env *string) (*model.ConformanceListView, error)
}

// ConformanceRechecker 立刻重查（conformance.Rechecker 满足）
type ConformanceRechecker interface {
	Recheck(ctx context.Context, clusterID, namespace, name string, env *string, canSeeNames bool) (*model.ConformanceView, error)
}

// ConformanceHandler 接入体检：一个服务的（服务详情的卡）、全部服务的一览、立刻重查
type ConformanceHandler struct {
	svc     conformanceReader
	recheck ConformanceRechecker // nil = 立刻重查没接上（接口 404）
}

// NewConformanceHandler 创建接入体检 Handler；recheck 为 nil 时立刻重查返回 404
func NewConformanceHandler(svc conformanceReader, recheck ConformanceRechecker) *ConformanceHandler {
	return &ConformanceHandler{svc: svc, recheck: recheck}
}

// Service GET /api/v2/observe/services/{namespace}/{name}/conformance?cluster_id&env：
// 「收到了但不认识的名字」只给能看链路属性的人（traces.read），其余人只给数（hidden）；集群还没有快照时 404 not_found
func (h *ConformanceHandler) Service(w http.ResponseWriter, r *http.Request) {
	clusterID, ns, name := handler.ClusterIDFromQuery(r), r.PathValue("namespace"), r.PathValue("name")
	if clusterID == "" || ns == "" || name == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "要带 cluster_id、命名空间与服务名")
		return
	}
	env, ok := handler.EnvParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "env 太长")
		return
	}
	out, err := h.svc.GetServiceConformance(r.Context(), clusterID, ns, name, env, handler.CallerCan(r, middleware.PermTracesRead))
	if err != nil {
		handler.WriteInternalError(w, "读取接入体检失败", err)
		return
	}
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个集群还没有数据")
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// List GET /api/v2/observe/conformance?cluster_id&env：全部服务的一览（缺项多的在前）；集群还没有快照时 404 not_found
func (h *ConformanceHandler) List(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	env, ok := handler.EnvParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "env 太长")
		return
	}
	out, err := h.svc.ListConformance(r.Context(), clusterID, env)
	if err != nil {
		handler.WriteInternalError(w, "读取接入体检一览失败", err)
		return
	}
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个集群还没有数据")
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// Recheck POST /api/v2/observe/services/{namespace}/{name}/conformance/recheck?cluster_id&env：让 Agent 现查这个服务，
// 交回与 Service 同形的体检。同一集群同一服务名 1 分钟一次，超了 429 rate_limited（带 Retry-After 秒数）；
// 快照里没见过的服务名 404 not_found（不下发）；这个集群排着的查询满了 429 rate_limited
func (h *ConformanceHandler) Recheck(w http.ResponseWriter, r *http.Request) {
	if h.recheck == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "立刻重查没有接上")
		return
	}
	clusterID, ns, name := handler.ClusterIDFromQuery(r), r.PathValue("namespace"), r.PathValue("name")
	if clusterID == "" || ns == "" || name == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "要带 cluster_id、命名空间与服务名")
		return
	}
	env, ok := handler.EnvParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "env 太长")
		return
	}
	// 快照里没见过的服务名不下发：限频按服务名记，换一个名字就是一条新指令
	otel, err := h.svc.GetOTelSnapshot(r.Context(), clusterID)
	if err != nil {
		handler.WriteInternalError(w, "读观测快照失败", err)
		return
	}
	if !handler.ServiceSeen(otel, name) {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个集群的链路里没有这个服务")
		return
	}
	out, err := h.recheck.Recheck(r.Context(), clusterID, ns, name, env, handler.CallerCan(r, middleware.PermTracesRead))
	var tooSoon *conformance.RecheckTooSoonError
	var agentErr *conformance.RecheckAgentError
	switch {
	case err == nil:
		handler.WriteJSON(w, http.StatusOK, out)
	case errors.As(err, &tooSoon):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(tooSoon.RetryAfter.Seconds()))))
		handler.WriteViewError(w, http.StatusTooManyRequests, handler.CodeRateLimited, "这个服务刚重查过，1 分钟后再试")
	case errors.Is(err, mq.ErrQueryBacklogFull):
		handler.WriteQueryBacklogFull(w)
	case errors.Is(err, model.ErrInvalidCommand):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "服务名不合格")
	case errors.Is(err, model.ErrClusterOffline):
		handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeClusterOffline, "集群不在线：没有可接收指令的 Station")
	case errors.Is(err, mq.ErrWaitTimeout), errors.Is(err, mq.ErrNotDelivered), errors.Is(err, context.DeadlineExceeded):
		handler.WriteViewError(w, http.StatusGatewayTimeout, handler.CodeUpstreamTimeout, "等待 Station 现查超时，请稍后重试")
	case errors.As(err, &agentErr):
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "Station 现查失败")
	default:
		handler.WriteInternalError(w, "立刻重查失败", err)
	}
}
