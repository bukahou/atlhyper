package toolbase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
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
	// CodeCodeBudgetExhausted 这一次调查读代码的次数用完了（一次调查里代码工具与对代码托管的请求都有上限）
	CodeCodeBudgetExhausted = "code_budget_exhausted"
	CodeFailed              = "failed"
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
	case errors.Is(err, toolkit.ErrCodeBudgetExhausted):
		return CodeCodeBudgetExhausted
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
	case CodeCodeBudgetExhausted:
		return http.StatusTooManyRequests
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
	Includes  []string     // 结果除命中的用法之外还带了哪几类内容（如工作负载现状里的容器日志）
	// Redactions 结果（或失败说明）交出去之前兜底换掉的计数
	Redactions []scrub.Count
}

// auditBody 审计里记的调用说明
type auditBody struct {
	Channel   Channel         `json:"channel"`
	Via       string          `json:"via,omitempty"`
	Cluster   string          `json:"cluster,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
	Access    *toolkit.Access `json:"access,omitempty"`
	Label     string          `json:"label,omitempty"`
	Includes  []string        `json:"includes,omitempty"`
	// Redactions 交出去的结果与这里记的参数，兜底各换掉了几处疑似凭据（只计数）
	Redactions []scrub.Count `json:"redactions,omitempty"`
}

// marshalAuditBody 审计里的调用说明：不转义尖括号（占位 <REDACTED:…> 在审计页上原样可读）
func marshalAuditBody(b auditBody) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(b); err != nil {
		return ""
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// AuditEntry 一次工具调用的审计行：底座与 MCP 入口（入口自己判定的失败）共用这一个构造函数
func AuditEntry(c Caller, call Call, rec AuditRecord) *database.AuditLog {
	p := policyOf(c.Channel)
	// 审计里记的参数同样过兜底（模型可能把看到的凭据抄进参数）；换过之后不是 JSON 的不记
	params, argCounts := scrub.Text(call.Params)
	var args json.RawMessage
	if json.Valid([]byte(params)) {
		args = json.RawMessage(params)
	}
	body := marshalAuditBody(auditBody{Channel: c.Channel, Via: c.Via, Cluster: call.ClusterID, Arguments: args, Access: rec.Access, Label: rec.Label, Includes: rec.Includes,
		Redactions: scrub.Merge(rec.Redactions, argCounts)})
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
		Path:         AuditPathOf(call.Name),
		RequestBody:  truncate.Runes(body, maxAuditBodyRunes, "…"),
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
	target := rec.Target
	if target == nil {
		target = c.About
	}
	if target != nil {
		entry.Target = &database.AuditTarget{Kind: target.Kind, Namespace: target.Namespace, Name: target.Name}
	}
	return entry
}

// auditPathPrefix 工具调用在审计里记的「路径」：前缀 + 工具名（写与读都用这一处）
const auditPathPrefix = "tools/call/"

// AuditPathOf 工具调用记进审计的路径
func AuditPathOf(tool string) string { return auditPathPrefix + tool }

// ToolOfAuditPath 审计里记的路径是不是一次工具调用（AI / MCP）；是的话给出工具名
func ToolOfAuditPath(path string) (string, bool) {
	if !strings.HasPrefix(path, auditPathPrefix) {
		return "", false
	}
	return strings.TrimPrefix(path, auditPathPrefix), true
}
