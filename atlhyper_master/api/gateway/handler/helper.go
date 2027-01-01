// Package handler 各子目录的处理函数共用的零件：写响应与出错原因、取参数与时间窗、看权限与记「谁」。
// 处理函数在子目录里，一个领域一个；子目录引用这里，这里不引用子目录。
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"AtlHyper/common/logger"
)

var handlerLog = logger.Module("Handler")

// WriteJSON 写入 JSON 响应（导出供子包使用）
func WriteJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// WriteError 写入错误响应（导出供子包使用）
// 服务端出错（500）一律带 code internal：页面按代码说，不看文字
func WriteError(w http.ResponseWriter, status int, message string) {
	if status == http.StatusInternalServerError {
		WriteViewError(w, status, CodeInternal, message)
		return
	}
	WriteJSON(w, status, map[string]string{"error": message})
}

// WriteInternalError 服务端出错：原因只进日志，响应只给一句说明（不把库路径、SQL 等内部细节交给看的人）
func WriteInternalError(w http.ResponseWriter, message string, err error) {
	handlerLog.Error(message, "err", err)
	WriteViewError(w, http.StatusInternalServerError, CodeInternal, message)
}

// errCauseWithheld 写在日志里原因那一格
var errCauseWithheld = errors.New("原因里可能带凭据，没有写出来")

// WriteInternalErrorNoCause 同 WriteInternalError，用在原因里可能带凭据的几块（模型服务商与它的密钥、GitHub、令牌、发件设置）：
// 日志只写是哪一步，⛔ 不写错误原文
func WriteInternalErrorNoCause(w http.ResponseWriter, message string, err error) {
	shown := errCauseWithheld
	if logger.Canceled(err) {
		shown = context.Canceled
	}
	WriteInternalError(w, message, shown)
}

// ClusterIDFromQuery 提取集群 ID（查询参数 cluster_id；全部端点统一这一种写法）
func ClusterIDFromQuery(r *http.Request) string {
	return r.URL.Query().Get("cluster_id")
}

// RequireClusterID 取集群 ID；没给时写 400 invalid_params 并返回 false
func RequireClusterID(w http.ResponseWriter, r *http.Request) (string, bool) {
	clusterID := ClusterIDFromQuery(r)
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return "", false
	}
	return clusterID, true
}

// RetentionDays 保留期折成天给页面照着说（不足一天按一天）；<= 0（不清理）为 0
func RetentionDays(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int((d + 24*time.Hour - 1) / (24 * time.Hour))
}
