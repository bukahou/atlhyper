package handler

import "net/http"

// ViewErrorCode 新接口出错时的原因（与规格里的 ViewErrorCode 枚举一致）；前端只按它显示原因
type ViewErrorCode string

const (
	CodeInvalidParams       ViewErrorCode = "invalid_params"
	CodeNotFound            ViewErrorCode = "not_found"
	CodeClusterOffline      ViewErrorCode = "cluster_offline"
	CodeUpstreamTimeout     ViewErrorCode = "upstream_timeout"
	CodeUpstreamUnavailable ViewErrorCode = "upstream_unavailable"
	CodeForbiddenField      ViewErrorCode = "forbidden_field"
	// CodePlanState 方案当前的状态不允许这样做（如已经批准过）
	CodePlanState ViewErrorCode = "plan_state"
	// CodeTargetBusy 同一个对象上已经有方案在执行或观察
	CodeTargetBusy ViewErrorCode = "target_busy"
	// CodePostmortemState 事件还没恢复，或复盘已确认
	CodePostmortemState ViewErrorCode = "postmortem_state"
	// CodeDrafting 这起事件的复盘正在起草
	CodeDrafting ViewErrorCode = "drafting"
	// CodeInternal 服务端出错（原因只进日志）
	CodeInternal ViewErrorCode = "internal"
	// CodeNoSnapshot 集群还没上报快照（Agent 刚接入或一直没连上）
	CodeNoSnapshot ViewErrorCode = "no_snapshot"
)

// ViewError 出错响应：{"error": "…", "code": "…"}
type ViewError struct {
	Error string        `json:"error"`
	Code  ViewErrorCode `json:"code"`
}

// FieldError 表单某一项不合格（规格 FieldError）：界面把提示标在 field 那一项上
type FieldError struct {
	Error string        `json:"error"`
	Code  ViewErrorCode `json:"code"`
	Field string        `json:"field"` // 请求里不合格的那个字段名
}

// WriteFieldError 某一项不合格：400 + invalid_params + 字段名
func WriteFieldError(w http.ResponseWriter, field, message string) {
	WriteJSON(w, http.StatusBadRequest, FieldError{Error: message, Code: CodeInvalidParams, Field: field})
}

// WriteViewError 写带原因代码的出错响应
func WriteViewError(w http.ResponseWriter, status int, code ViewErrorCode, message string) {
	WriteJSON(w, status, ViewError{Error: message, Code: code})
}
