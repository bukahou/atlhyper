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
)

// ViewError 出错响应：{"error": "…", "code": "…"}
type ViewError struct {
	Error string        `json:"error"`
	Code  ViewErrorCode `json:"code"`
}

// WriteViewError 写带原因代码的出错响应
func WriteViewError(w http.ResponseWriter, status int, code ViewErrorCode, message string) {
	WriteJSON(w, status, ViewError{Error: message, Code: code})
}
