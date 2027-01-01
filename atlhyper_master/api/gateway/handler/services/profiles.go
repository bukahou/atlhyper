package services

import (
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/services/profiles"
	"AtlHyper/atlhyper_master/shared/model"
)

// 抓取请求只有几个短字段
const maxProfileBody = 4 << 10

// ProfilesHandler 服务详情「剖析」页签（S3）
type ProfilesHandler struct {
	svc profiles.Profiles // nil = 没有接上（返回 404）
}

// NewProfilesHandler 创建剖析 Handler
func NewProfilesHandler(svc profiles.Profiles) *ProfilesHandler {
	return &ProfilesHandler{svc: svc}
}

func (h *ProfilesHandler) ready(w http.ResponseWriter) bool {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "剖析没有接上")
		return false
	}
	return true
}

// serviceParams cluster_id、namespace、service 都要给；env 可不带（不带 = 不分环境）
func serviceParams(w http.ResponseWriter, r *http.Request) (clusterID, namespace, service string, env *string, ok bool) {
	q := r.URL.Query()
	clusterID, namespace, service = q.Get("cluster_id"), q.Get("namespace"), q.Get("service")
	if clusterID == "" || namespace == "" || service == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "cluster_id、namespace、service 都要给")
		return "", "", "", nil, false
	}
	if env, ok = handler.EnvParam(r); !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "env 太长")
		return "", "", "", nil, false
	}
	return clusterID, namespace, service, env, true
}

// Targets GET /api/v2/profiles/targets?cluster_id&namespace&service&env
func (h *ProfilesHandler) Targets(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	clusterID, namespace, service, env, ok := serviceParams(w, r)
	if !ok {
		return
	}
	t, err := h.svc.Targets(r.Context(), clusterID, namespace, service, env)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取能抓的 Pod 失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, t)
}

// List GET /api/v2/profiles?cluster_id&namespace&service&env
func (h *ProfilesHandler) List(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	clusterID, namespace, service, env, ok := serviceParams(w, r)
	if !ok {
		return
	}
	l, err := h.svc.List(r.Context(), clusterID, namespace, service, env)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取剖析列表失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, l)
}

// Get GET /api/v2/profiles/{id}
func (h *ProfilesHandler) Get(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	id := r.PathValue("id")
	if id == "" || len(id) > 64 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "剖析编号不对")
		return
	}
	p, err := h.svc.Get(r.Context(), id)
	switch {
	case errors.Is(err, model.ErrProfileNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "读取剖析失败")
	default:
		handler.WriteJSON(w, http.StatusOK, p)
	}
}

// Capture POST /api/v2/profiles（同步：抓取 + 解析，CPU 最长 30 秒 + 余量，在网关的写超时之内）
func (h *ProfilesHandler) Capture(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	var req model.ProfileCaptureRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProfileBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求体不合格")
		return
	}
	// 抓的那个 Pod 在请求体里：交给审计当对象
	middleware.RecordAuditTarget(r.Context(), req.Namespace, req.Pod)
	userID, _ := middleware.GetUserID(r.Context())
	p, err := h.svc.Capture(r.Context(), req, handler.ActorOf(r), userID)
	switch {
	case profiles.IsTargetError(err):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrProfileUnreached):
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, err.Error())
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "抓取剖析失败")
	default:
		handler.WriteJSON(w, http.StatusCreated, p)
	}
}
