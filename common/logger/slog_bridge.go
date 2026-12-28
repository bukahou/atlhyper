package logger

import (
	"context"
	"log/slog"
	"slices"
)

// Slog 交给只认 *slog.Logger 的库：与模块日志器一样，每条都用写的那一刻的格式、级别与出口，之后再 Init、装出口也跟得上
func (m *ModuleLogger) Slog() *slog.Logger {
	return slog.New(currentHandler{}).With(m.attrs...)
}

// currentHandler 每条记录都转给此刻的全局日志器；derive 是一路 With / WithGroup 加上的
type currentHandler struct {
	derive []func(slog.Handler) slog.Handler
}

func (h currentHandler) now() slog.Handler {
	handler := current().Handler()
	for _, f := range h.derive {
		handler = f(handler)
	}
	return handler
}

func (h currentHandler) with(f func(slog.Handler) slog.Handler) slog.Handler {
	return currentHandler{derive: append(slices.Clone(h.derive), f)}
}

func (h currentHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.now().Enabled(ctx, level)
}
func (h currentHandler) Handle(ctx context.Context, record slog.Record) error {
	return h.now().Handle(ctx, record)
}
func (h currentHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.with(func(next slog.Handler) slog.Handler { return next.WithAttrs(attrs) })
}
func (h currentHandler) WithGroup(name string) slog.Handler {
	return h.with(func(next slog.Handler) slog.Handler { return next.WithGroup(name) })
}
