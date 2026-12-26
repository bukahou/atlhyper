// atlhyper_master_v2/gateway/middleware/logging.go
// 日志中间件
package middleware

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/common/logger"
)

var log = logger.Module("Gateway")

// 慢请求阈值
const slowRequestThreshold = 1 * time.Second

// StatusClientClosedRequest 看的人没等到结果就走了（切走页面、关掉标签页）。不是标准状态码，沿用 nginx 的写法；
// 对方已经收不到，只用在日志与收请求的段里：不算服务端出错
const StatusClientClosedRequest = 499

// patientFor 等了这么久才断开的不算「自己走了」：多半是等到了时限（页面自己的时限、中间代理的时限），
// 服务端就是没答上来。比主控等 Agent 的上限（30 秒）短一点
const patientFor = 25 * time.Second

// responseWriter 包装 ResponseWriter 以获取状态码
type responseWriter struct {
	http.ResponseWriter
	ctx        context.Context      // 请求的 ctx：对方断开时取消
	waited     func() time.Duration // 从收到请求到现在
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	if code >= http.StatusInternalServerError && errors.Is(rw.ctx.Err(), context.Canceled) && rw.waited() < patientFor {
		code = StatusClientClosedRequest
	}
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

// Unwrap 让 http.ResponseController 拿到底层连接（流式响应逐块续期写超时）
func (rw *responseWriter) Unwrap() http.ResponseWriter { return rw.ResponseWriter }

// Flush 实现 http.Flusher 接口（SSE 流式响应需要）
func (rw *responseWriter) Flush() {
	if f, ok := rw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Logging 日志中间件
// 智能日志级别：
// - 非 2xx 响应 → INFO
// - 慢请求 (>1s) → INFO
// - 非 GET 请求 → INFO
// - 其他 → DEBUG
func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		// 包装 ResponseWriter
		rw := &responseWriter{ResponseWriter: w, ctx: r.Context(), waited: func() time.Duration { return time.Since(start) }, statusCode: http.StatusOK}

		// 处理请求
		next.ServeHTTP(rw, r)

		// 计算耗时
		duration := time.Since(start)

		// 判断是否需要输出 INFO 日志
		isError := rw.statusCode < 200 || rw.statusCode >= 400
		isSlow := duration > slowRequestThreshold
		isWriteRequest := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions

		// 带请求的 ctx：外层记了段时，发出去的这条日志带上它的 trace / span id
		if isError || isSlow || isWriteRequest {
			log.InfoContext(r.Context(), "HTTP 请求",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rw.statusCode,
				"duration", logger.Duration(duration),
			)
		} else {
			log.DebugContext(r.Context(), "HTTP 请求",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rw.statusCode,
				"duration", logger.Duration(duration),
			)
		}
	})
}
