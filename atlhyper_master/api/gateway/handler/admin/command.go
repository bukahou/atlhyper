// atlhyper_master_v2/gateway/handler/command.go
// 指令下发 API Handler
// 创建指令通过 CommandService，查询状态通过 Query
package admin

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/service"
)

// CommandHandler 指令 Handler
type CommandHandler struct {
	svc service.Service
}

// NewCommandHandler 创建 CommandHandler
func NewCommandHandler(svc service.Service) *CommandHandler {
	return &CommandHandler{svc: svc}
}

// GetStatus 获取指令状态
func (h *CommandHandler) GetStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	commandID := r.PathValue("id")
	if commandID == "" {
		handler.WriteError(w, http.StatusBadRequest, "command_id required")
		return
	}

	// 通过 Query 层查询状态
	status, err := h.svc.GetCommandStatus(r.Context(), commandID)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "failed to get command status")
		return
	}
	if status == nil {
		handler.WriteError(w, http.StatusNotFound, "command not found")
		return
	}

	// bus 内存里的结果带 Output（交给同步等待方），返回前换成只含执行结论的副本
	resp := *status
	if status.Result != nil {
		meta := status.Result.Metadata()
		resp.Result = &meta
	}
	handler.WriteJSON(w, http.StatusOK, resp)
}
