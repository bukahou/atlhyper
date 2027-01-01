package settings

import (
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/shared/model"
)

// 白名单最多 20 条，每条很短
const maxAutonomyBody = 16 << 10

// AutonomyHandler 设置 · AI 的「AtlHyper 能做到哪一步」与「限制」（A2）
type AutonomyHandler struct {
	svc actions.AutonomySettings // nil = 没有接上（返回 404）
}

// NewAutonomyHandler 创建档位 Handler
func NewAutonomyHandler(svc actions.AutonomySettings) *AutonomyHandler {
	return &AutonomyHandler{svc: svc}
}

// Get GET /api/v2/ai/autonomy
func (h *AutonomyHandler) Get(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "档位没有接上")
		return
	}
	a, err := h.svc.GetAutonomy(r.Context())
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取档位失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, a)
}

// Put PUT /api/v2/ai/autonomy {"level": 2, "allowlist": []}（改的人取自登录主体）
func (h *AutonomyHandler) Put(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "档位没有接上")
		return
	}
	var body model.AutonomyUpdate
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAutonomyBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求体不合格")
		return
	}
	a, err := h.svc.SetAutonomy(r.Context(), body, handler.ActorOf(r))
	switch {
	case errors.Is(err, model.ErrAutonomyInvalid):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrAnalysisNotConfigured):
		handler.WriteViewError(w, http.StatusConflict, handler.CodeAnalysisNotConfigured, err.Error())
	case err != nil:
		handler.WriteInternalError(w, "保存档位失败", err)
	default:
		handler.WriteJSON(w, http.StatusOK, a)
	}
}
