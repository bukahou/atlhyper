package logger

import (
	"context"
	"errors"
	"log/slog"
)

// Canceled 这个错误只是「这边不要了」：看的人切走了页面、程序正在停机，上面把 ctx 取消了。不算出错。
// 等到时限（context.DeadlineExceeded）不算在内：那是没做成。
// 几个错误合在一起时，每一个都是取消才算；合着别的错误的照旧算出错。
func Canceled(err error) bool {
	for err != nil {
		if err == context.Canceled {
			return true
		}
		if same, ok := err.(interface{ Is(error) bool }); ok && same.Is(context.Canceled) { // 标准库的网络连接有自己的一种取消
			return true
		}
		if several, ok := err.(interface{ Unwrap() []error }); ok {
			all := several.Unwrap()
			for _, one := range all {
				if !Canceled(one) {
					return false
				}
			}
			return len(all) > 0
		}
		err = errors.Unwrap(err)
	}
	return false
}

// canceledHandler 套在全部出口外面：带着的错误只是取消时，WARN / ERROR 的日志记成 INFO。话与字段照写，不算出错
type canceledHandler struct{ next slog.Handler }

func (h canceledHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l)
}

func (h canceledHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level > slog.LevelInfo && carriesCanceled(r) {
		r.Level = slog.LevelInfo
		if !h.next.Enabled(ctx, r.Level) {
			return nil
		}
	}
	return h.next.Handle(ctx, r)
}

func (h canceledHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return canceledHandler{next: h.next.WithAttrs(attrs)}
}

func (h canceledHandler) WithGroup(name string) slog.Handler {
	return canceledHandler{next: h.next.WithGroup(name)}
}

func carriesCanceled(r slog.Record) (found bool) {
	r.Attrs(func(a slog.Attr) bool {
		err, ok := a.Value.Any().(error)
		found = ok && Canceled(err)
		return !found
	})
	return found
}
