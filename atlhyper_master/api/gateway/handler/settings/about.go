// 设置 · 关于
package settings

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/service"
)

// AboutHandler GET /api/v2/about
type AboutHandler struct {
	svc service.QueryAbout
}

// NewAboutHandler 创建 AboutHandler
func NewAboutHandler(svc service.QueryAbout) *AboutHandler {
	return &AboutHandler{svc: svc}
}

// Get 各组件的版本与状态
func (h *AboutHandler) Get(w http.ResponseWriter, r *http.Request) {
	about, err := h.svc.GetAbout(r.Context())
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取组件状态失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, about)
}
