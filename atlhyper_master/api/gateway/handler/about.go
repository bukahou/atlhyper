// atlhyper_master_v2/gateway/handler/about.go
// 设置 · 关于
package handler

import (
	"net/http"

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
		writeError(w, http.StatusInternalServerError, "读取组件状态失败")
		return
	}
	writeJSON(w, http.StatusOK, about)
}
