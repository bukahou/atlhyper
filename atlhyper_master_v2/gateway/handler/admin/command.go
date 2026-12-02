// atlhyper_master_v2/gateway/handler/command.go
// 指令下发 API Handler
// 创建指令通过 CommandService，查询状态通过 Query
package admin

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/common/logger"
)

var cmdHandlerLog = logger.Module("CommandHandler")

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

	// 解析 commandID: /api/v2/commands/{id}
	path := strings.TrimPrefix(r.URL.Path, "/api/v2/commands/")
	commandID := strings.TrimSuffix(path, "/")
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

// CommandHistoryResponse 命令历史响应
type CommandHistoryResponse struct {
	ID              int64      `json:"id"`
	CommandID       string     `json:"commandId"`
	ClusterID       string     `json:"clusterId"`
	Source          string     `json:"source"`
	UserID          int64      `json:"userId"`
	Action          string     `json:"action"`
	TargetKind      string     `json:"targetKind"`
	TargetNamespace string     `json:"targetNamespace"`
	TargetName      string     `json:"targetName"`
	Params          string     `json:"params"`
	Status          string     `json:"status"`
	Result          string     `json:"result"`
	ErrorMessage    string     `json:"errorMessage"`
	CreatedAt       time.Time  `json:"createdAt"`
	StartedAt       *time.Time `json:"startedAt"`
	FinishedAt      *time.Time `json:"finishedAt"`
	DurationMs      int64      `json:"durationMs"`
}

// parseIntOrDefault 解析整数，失败返回默认值
func parseIntOrDefault(s string, defaultVal int) int {
	if s == "" {
		return defaultVal
	}
	val, err := strconv.Atoi(s)
	if err != nil {
		return defaultVal
	}
	return val
}
