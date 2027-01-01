// atlhyper_master_v2/gateway/handler/audit.go
// 审计日志 API Handler
package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/truncate"
)

// AuditHandler 审计日志 Handler
type AuditHandler struct {
	svc       service.Query
	retention time.Duration // 保留多久（<= 0 不清理），随列表下发给页面照着说
}

// NewAuditHandler 创建 AuditHandler
func NewAuditHandler(svc service.Query, retention time.Duration) *AuditHandler {
	return &AuditHandler{svc: svc, retention: retention}
}

// AuditLogResponse 审计日志响应
type AuditLogResponse struct {
	ID             int64  `json:"id"`
	Timestamp      string `json:"timestamp"`
	UserID         int64  `json:"userId"`
	Username       string `json:"username"`
	Role           int    `json:"role"`
	Source         string `json:"source"`
	Action         string `json:"action"`
	Resource       string `json:"resource"`
	Method         string `json:"method"`
	Path           string `json:"path"`
	RequestSummary string `json:"requestSummary,omitempty"`
	Status         int    `json:"status"`
	Success        bool   `json:"success"`
	ErrorMessage   string `json:"errorMessage,omitempty"`
	IP             string `json:"ip"`
	DurationMs     int64  `json:"durationMs"`
	CommandID      string `json:"commandId,omitempty"` // 这次操作下发的指令；展开时按它取执行结果
	// CommandStatus 下发的指令的执行状态（列表的「结果」按它显示）；没有指令时不出现
	CommandStatus string `json:"commandStatus,omitempty"`
	// Operation 集群操作是哪一种（scale / restart / image / cordon / uncordon / logs / data，取自操作接口路径的最后一段）；别的记录不出现
	Operation string `json:"operation,omitempty"`
	// Tool AI / MCP 的工具调用：哪个工具；别的记录不出现
	Tool string `json:"tool,omitempty"`
	// Target 这次操作的对象；记不出来（或改版前的记录）为 null
	Target *database.AuditTarget `json:"target"`
	// TargetName 对象只记了编号的告警条件、事件、方案：给人看的名字（条件名要有通知设置的权限）；查不到或别的对象不出现
	TargetName *model.AuditTargetName `json:"targetName,omitempty"`
	// FoldedCount 合起来记的一条代表多少次（从 timestamp 起的 durationMs 里）；平常的记录不出现
	FoldedCount int `json:"foldedCount,omitempty"`
	// PlanGaps 批准方案（人批准、AtlHyper 自动执行或没自动执行）那一刻缺的几项（空数组 = 都齐）；别的操作与改版前的记录不出现
	PlanGaps []model.PlanNeedGap `json:"planGaps,omitempty"`
}

// List 获取审计日志列表
// GET /api/v2/audit/logs
// 查询参数：userId, source, action, kind（operation / read）, success（true / false）, since, until, limit, offset
func (h *AuditHandler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	opts, err := parseAuditQuery(r.URL.Query())
	if err != nil {
		handler.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// 查询日志
	logs, err := h.svc.ListAuditLogs(ctx, opts)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "获取审计日志失败")
		return
	}

	// 查询总数
	total, err := h.svc.CountAuditLogs(ctx, opts)
	if err != nil {
		total = int64(len(logs))
	}

	// 只记了编号的条件与事件补上名字（条件名与通知设置同一个权限）
	targets := make([]database.AuditTarget, 0, len(logs))
	for _, log := range logs {
		if log.Target != nil {
			targets = append(targets, *log.Target)
		}
	}
	names := h.svc.AuditTargetNames(ctx, targets, handler.CanSeeConditionSpecifics(r))

	// 转换响应
	responses := make([]AuditLogResponse, 0, len(logs)) // 没有记录时返回空数组，不是 null
	for _, log := range logs {
		var targetName *model.AuditTargetName
		if log.Target != nil {
			if n, ok := names[*log.Target]; ok {
				targetName = &n
			}
		}
		responses = append(responses, AuditLogResponse{
			ID:             log.ID,
			Timestamp:      log.Timestamp.Format(time.RFC3339),
			UserID:         log.UserID,
			Username:       log.Username,
			Role:           log.Role,
			Source:         log.Source,
			Action:         log.Action,
			Resource:       log.Resource,
			Method:         log.Method,
			Path:           log.Path,
			RequestSummary: summarizeRequest(log.RequestBody),
			Status:         log.StatusCode,
			Success:        log.Success,
			ErrorMessage:   log.ErrorMessage,
			IP:             log.IP,
			DurationMs:     log.DurationMs,
			CommandID:      log.CommandID,
			CommandStatus:  log.CommandStatus,
			Operation:      opsOperationOf(log.Path),
			Tool:           toolOf(log.Path),
			Target:         log.Target,
			TargetName:     targetName,
			PlanGaps:       planGapsOf(log),
			FoldedCount:    log.FoldedCount,
		})
	}

	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message":       "获取成功",
		"data":          responses,
		"total":         total,
		"retentionDays": handler.RetentionDays(h.retention),
	})
}

// opsPathPrefix 集群操作接口的路径前缀：/api/v2/ops/<种类>/<操作>
const opsPathPrefix = "/api/v2/ops/"

// opsOperationOf 集群操作的那一种（路径最后一段）；不是集群操作为空串
func opsOperationOf(p string) string {
	if !strings.HasPrefix(p, opsPathPrefix) {
		return ""
	}
	return path.Base(p)
}

// toolOf AI / MCP 工具调用的工具名；不是工具调用为空串
func toolOf(p string) string {
	tool, _ := toolbase.ToolOfAuditPath(p)
	return tool
}

// summarizeRequest 摘要请求体（库里已脱敏）：按字符截，不把中日文切成乱码
func summarizeRequest(body string) string {
	return truncate.Runes(body, 100, "...")
}

// parseAuditQuery 解析审计列表的查询参数。新加的筛选（kind、success）和时间写错时直接拒绝，
// 不静默当成「不筛」，免得用户以为看到的是筛选后的结果。
func parseAuditQuery(query url.Values) (database.AuditQueryOpts, error) {
	opts := database.AuditQueryOpts{Limit: 50}
	if v := query.Get("userId"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			opts.UserID = id
		}
	}
	opts.Source = query.Get("source")
	opts.Action = query.Get("action")
	if v := query.Get("kind"); v != "" {
		if _, ok := database.AuditActionsByKind[v]; !ok {
			return opts, fmt.Errorf("kind 只能是 operation 或 read")
		}
		opts.Kind = v
	}
	if v := query.Get("success"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return opts, fmt.Errorf("success 只能是 true 或 false")
		}
		opts.Success = &b
	}
	for _, p := range []struct {
		key string
		dst *time.Time
	}{{"since", &opts.Since}, {"until", &opts.Until}} {
		if v := query.Get(p.key); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return opts, fmt.Errorf("%s 要用 RFC 3339 时间", p.key)
			}
			*p.dst = t
		}
	}
	if v := query.Get("limit"); v != "" {
		if limit, err := strconv.Atoi(v); err == nil && limit > 0 {
			opts.Limit = min(limit, 200)
		}
	}
	if v := query.Get("offset"); v != "" {
		if offset, err := strconv.Atoi(v); err == nil && offset >= 0 {
			opts.Offset = offset
		}
	}
	return opts, nil
}

// planGapsOf 审计里记的批准方案那一刻缺的几项；没记（别的操作、改版前）或读不出时为 nil（不出现）
func planGapsOf(log *database.AuditLog) []model.PlanNeedGap {
	if log.PlanGapsJSON == "" {
		return nil
	}
	gaps := []model.PlanNeedGap{}
	if err := json.Unmarshal([]byte(log.PlanGapsJSON), &gaps); err != nil {
		return nil
	}
	return gaps
}
