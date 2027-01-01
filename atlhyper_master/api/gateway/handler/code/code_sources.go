package code

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/shared/model"
)

// CodeSources 代码来源（codelocate.Locator 满足）
type CodeSources interface {
	Sources(ctx context.Context, clusterID string) (*model.CodeSourceList, error)
	Source(ctx context.Context, clusterID, namespace, name string, env *string) (*model.ServiceCodeSourceDetail, error)
	Register(ctx context.Context, clusterID string, items []codelocate.RegistrationInput) (*model.CodeRegistrationResult, error)
	Unregister(ctx context.Context, namespace, service string, env *string) error
}

// CodeSourcesHandler 代码来源：读要 code.read（仓库与提交是内容级），登记要 github.manage（记审计）
type CodeSourcesHandler struct {
	svc CodeSources
}

// NewCodeSourcesHandler 创建；svc 为 nil 时接口 404
func NewCodeSourcesHandler(svc CodeSources) *CodeSourcesHandler { return &CodeSourcesHandler{svc: svc} }

// maxRegistrationBody 登记请求体的上限（50 项）
const maxRegistrationBody = 64 << 10

func (h *CodeSourcesHandler) ready(w http.ResponseWriter) bool {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "代码来源没有接上")
		return false
	}
	return true
}

// List GET /api/v2/code/sources?cluster_id= — 服务的代码来源，缺来源的在前
func (h *CodeSourcesHandler) List(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	res, err := h.svc.Sources(r.Context(), clusterID)
	if err != nil {
		handler.WriteInternalError(w, "查代码来源失败", err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, res)
}

// Detail GET /api/v2/code/sources/{namespace}/{name}?cluster_id=&env= — 一个服务的代码来源（env 不带 = 没报环境的那一行）
func (h *CodeSourcesHandler) Detail(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	clusterID := handler.ClusterIDFromQuery(r)
	env, ok := handler.EnvParam(r)
	if clusterID == "" || !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "缺少 cluster_id，或 env 太长")
		return
	}
	res, err := h.svc.Source(r.Context(), clusterID, r.PathValue("namespace"), r.PathValue("name"), env)
	switch {
	case errors.Is(err, codelocate.ErrServiceNotFound), errors.Is(err, codelocate.ErrEnvironmentRequired), errors.Is(err, codelocate.ErrEnvironmentUnknown):
		writeCodeReadError(w, err)
	case err != nil:
		handler.WriteInternalError(w, "查代码来源失败", err)
	default:
		handler.WriteJSON(w, http.StatusOK, res)
	}
}

type registrationItem struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// Environment 不带或 null = 各环境都算；"" = 只对没报环境的
	Environment *string `json:"environment"`
	Repo        string  `json:"repo"`
	Subdir      string  `json:"subdir"`
}

type registrationRequest struct {
	ClusterID string             `json:"clusterId"`
	Items     []registrationItem `json:"items"`
}

// Register PUT /api/v2/code/registrations — 一批登记（同一个（服务，环境）替换）；一项不合格时整批不写，说第几项、什么原因
func (h *CodeSourcesHandler) Register(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRegistrationBody))
	dec.DisallowUnknownFields()
	var req registrationRequest
	if err := dec.Decode(&req); err != nil || req.ClusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求体要是 {\"clusterId\", \"items\": [{\"namespace\", \"service\", \"environment\", \"repo\", \"subdir\"}]}")
		return
	}
	items := make([]codelocate.RegistrationInput, len(req.Items))
	for i, it := range req.Items {
		items[i] = codelocate.RegistrationInput{Namespace: it.Namespace, Service: it.Service, Environment: it.Environment, Repo: it.Repo, Subdir: it.Subdir}
	}
	if len(items) == 1 {
		middleware.RecordAuditTarget(r.Context(), items[0].Namespace, items[0].Service)
	}
	res, err := h.svc.Register(r.Context(), req.ClusterID, items)
	var inv *codelocate.InvalidRegistrationError
	switch {
	case errors.As(err, &inv):
		handler.WriteFieldProblem(w, "items", inv.Code, map[string]any{"index": inv.Index}, inv.Error())
	case err != nil:
		handler.WriteInternalError(w, "保存代码来源的登记失败", err)
	default:
		handler.WriteJSON(w, http.StatusOK, res)
	}
}

// Unregister DELETE /api/v2/code/registrations/{namespace}/{name}?env= — 删一条登记（env 不带 = 删「各环境都算」那条）
func (h *CodeSourcesHandler) Unregister(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	env, ok := handler.EnvParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "env 太长")
		return
	}
	err := h.svc.Unregister(r.Context(), r.PathValue("namespace"), r.PathValue("name"), env)
	switch {
	case errors.Is(err, codelocate.ErrRegistrationNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "没有这条登记")
	case err != nil:
		handler.WriteInternalError(w, "删代码来源的登记失败", err)
	default:
		handler.WriteJSON(w, http.StatusOK, map[string]string{"message": "已删除"})
	}
}
