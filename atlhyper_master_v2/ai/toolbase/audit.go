package toolbase

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/truncate"
)

// 失败的类别（审计的错误信息、MCP 的错误码都用它；按错误类型判，⛔ 不看文字）
const (
	CodePermissionDenied = "permission_denied"
	CodeWithheld         = "withheld"
	CodeInvalidParams    = "invalid_params"
	CodeUnknownTool      = "unknown_tool"
	CodeTimeout          = "timeout"
	CodeUnavailable      = "unavailable" // 依赖暂时不可用（集群离线）
	CodeFailed           = "failed"
)

// maxAuditBodyRunes 审计里记的调用说明（通道、参数、档）的上限
const maxAuditBodyRunes = 2000

// FailureCode 一次失败的类别
func FailureCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrWithheld):
		return CodeWithheld
	case errors.Is(err, toolkit.ErrPermissionDenied):
		return CodePermissionDenied
	case errors.Is(err, toolkit.ErrInvalidParams):
		return CodeInvalidParams
	case errors.Is(err, toolkit.ErrUnknownTool):
		return CodeUnknownTool
	case errors.Is(err, context.DeadlineExceeded):
		return CodeTimeout
	case errors.Is(err, model.ErrClusterOffline):
		return CodeUnavailable
	}
	return CodeFailed
}

// AuditStatus 审计里的状态码：按失败类别给出对应的 HTTP 语义（审计页据此筛选）
func AuditStatus(code string) int {
	switch code {
	case "":
		return http.StatusOK
	case CodePermissionDenied, CodeWithheld:
		return http.StatusForbidden
	case CodeInvalidParams, CodeUnknownTool:
		return http.StatusBadRequest
	case CodeTimeout:
		return http.StatusGatewayTimeout
	case CodeUnavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// AuditRecord 一次调用要记的事实（⛔ 不含工具输出）
type AuditRecord struct {
	Access    *toolkit.Access // 命中的用法；参数不合格等没解析出来时为 nil
	Label     string
	Code      string // 失败类别；空串 = 成功
	Status    int    // 审计的状态码；0 = 按 Code 取 AuditStatus
	Started   time.Time
	Duration  time.Duration
	CommandID string       // 这次调用经 Agent 下发的第一条指令
	Target    *toolkit.Ref // 这次调用查的第一个对象
}

// auditBody 审计里记的调用说明
type auditBody struct {
	Channel   Channel         `json:"channel"`
	Via       string          `json:"via,omitempty"`
	Cluster   string          `json:"cluster,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
	Access    *toolkit.Access `json:"access,omitempty"`
	Label     string          `json:"label,omitempty"`
}

// AuditEntry 一次工具调用的审计行：底座与 MCP 入口（入口自己判定的失败）共用这一个构造函数
func AuditEntry(c Caller, call Call, rec AuditRecord) *database.AuditLog {
	p := policyOf(c.Channel)
	var args json.RawMessage
	if json.Valid([]byte(call.Params)) {
		args = json.RawMessage(call.Params)
	}
	body, _ := json.Marshal(auditBody{Channel: c.Channel, Via: c.Via, Cluster: call.ClusterID, Arguments: args, Access: rec.Access, Label: rec.Label})
	status := rec.Status
	if status == 0 {
		status = AuditStatus(rec.Code)
	}
	entry := &database.AuditLog{
		Timestamp:    rec.Started,
		UserID:       c.Actor.UserID,
		Username:     c.Actor.Name,
		Role:         c.Actor.Level,
		Source:       p.audit.source,
		Action:       p.audit.action,
		Resource:     p.audit.resource,
		Method:       p.audit.method,
		Path:         "tools/call/" + call.Name,
		RequestBody:  truncate.Runes(string(body), maxAuditBodyRunes, "…"),
		StatusCode:   status,
		Success:      rec.Code == "",
		ErrorMessage: rec.Code,
		IP:           c.Origin.IP,
		UserAgent:    truncate.Runes(c.Origin.UserAgent, 200, "…"),
		DurationMs:   rec.Duration.Milliseconds(),
		CommandID:    rec.CommandID,
	}
	if c.Actor.Kind == ActorSystem {
		entry.UserID = 0
	}
	if rec.Target != nil {
		entry.Target = &database.AuditTarget{Kind: rec.Target.Kind, Namespace: rec.Target.Namespace, Name: rec.Target.Name}
	}
	return entry
}
