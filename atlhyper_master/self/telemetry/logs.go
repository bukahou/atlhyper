package telemetry

import (
	"context"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"

	"AtlHyper/common/logger"
)

// logScope 日志的 instrumentation scope（与 Go 模块路径同名）
const logScope = "AtlHyper/atlhyper_master_v2"

// installLogs 日志在 stdout 之外经 OTLP 发出：与链路同一份资源属性；带 ctx 写的日志带上链路的段；
// 记录里有 error 类型的值时由 SDK 按约定补 exception.type / exception.message。
// 关闭时先摘掉出口再关 SDK（之后的日志只写 stdout）
func installLogs(p *Provider, processor sdklog.Processor, res *resource.Resource) {
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(processor), sdklog.WithResource(res))
	logger.SetExport(otelslog.NewHandler(logScope, otelslog.WithLoggerProvider(lp), otelslog.WithVersion(buildVersion())))
	p.shutdowns = append(p.shutdowns, func(ctx context.Context) error {
		logger.SetExport(nil)
		return lp.Shutdown(ctx)
	})
}

// exportErrorEvery 导出出错时多久最多记一条
const exportErrorEvery = 5 * time.Minute

// exportErrorReporter 导出出错的留痕：第一次立刻记，之后每 exportErrorEvery 最多记一条并带上这段时间里又错了几次。
// 采集器长时间不在时不刷屏（日志也经 OTLP 发出，逐次记会变成「发不出 → 记一条 → 再发不出」）
type exportErrorReporter struct {
	clock func() time.Time
	warn  func(msg string, args ...any)

	mu         sync.Mutex
	last       time.Time
	suppressed int
}

func newExportErrorReporter(clock func() time.Time, warn func(msg string, args ...any)) *exportErrorReporter {
	return &exportErrorReporter{clock: clock, warn: warn}
}

// Handle 实现 otel.ErrorHandler
func (r *exportErrorReporter) Handle(err error) {
	now := r.clock()
	r.mu.Lock()
	if !r.last.IsZero() && now.Sub(r.last) < exportErrorEvery {
		r.suppressed++
		r.mu.Unlock()
		return
	}
	suppressed := r.suppressed
	r.last, r.suppressed = now, 0
	r.mu.Unlock()
	r.warn("OpenTelemetry 导出出错（日志照常写 stdout；之后每 5 分钟最多记一条，带上这段时间里又错了几次）",
		"err", err, "suppressedSinceLast", suppressed)
}
