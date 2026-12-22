package logger

import (
	"context"
	"log/slog"
)

// 只写本地输出（stdout）、不交给 SetExport 装的出口的字段键。
// 本地输出只有能读这个进程日志的人看得到；导出的日志进共用的存储，能读的人更多。
// 能认出具体的人或来源地址的，以及按设计不往外传的原始错误，用这几个键记：
// 出口按键去掉（组里的同样去掉），stdout 照写。
const (
	KeyUsername      = "username"      // 登录名
	KeyUserRole      = "userRole"      // 用户的角色
	KeyActor         = "actor"         // 做这件事的人（登录名）
	KeyClientAddress = "clientAddress" // 请求的来源地址
	KeyAgentError    = "agentError"    // Agent 回报的原始错误（原文里可能有 SQL 片段与内部地址）
)

// localOnlyKeys 不交给出口的键（唯一的一份）
var localOnlyKeys = map[string]struct{}{
	KeyUsername:      {},
	KeyUserRole:      {},
	KeyActor:         {},
	KeyClientAddress: {},
	KeyAgentError:    {},
}

// localOnlyFilter 包在出口外面：交给出口之前去掉 localOnlyKeys 里的字段
type localOnlyFilter struct{ next slog.Handler }

func (h localOnlyFilter) Enabled(ctx context.Context, l slog.Level) bool {
	return h.next.Enabled(ctx, l)
}

func (h localOnlyFilter) Handle(ctx context.Context, r slog.Record) error {
	found := false
	r.Attrs(func(a slog.Attr) bool {
		found = hasLocalOnly(a)
		return !found
	})
	if !found {
		return h.next.Handle(ctx, r)
	}
	kept := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		if a, ok := withoutLocalOnly(a); ok {
			kept.AddAttrs(a)
		}
		return true
	})
	return h.next.Handle(ctx, kept)
}

func (h localOnlyFilter) WithAttrs(attrs []slog.Attr) slog.Handler {
	return localOnlyFilter{next: h.next.WithAttrs(withoutLocalOnlyAttrs(attrs))}
}

func (h localOnlyFilter) WithGroup(name string) slog.Handler {
	return localOnlyFilter{next: h.next.WithGroup(name)}
}

// hasLocalOnly 这个字段（或组里的某个字段）是否只写本地
func hasLocalOnly(a slog.Attr) bool {
	if _, local := localOnlyKeys[a.Key]; local {
		return true
	}
	if v := a.Value.Resolve(); v.Kind() == slog.KindGroup {
		for _, g := range v.Group() {
			if hasLocalOnly(g) {
				return true
			}
		}
	}
	return false
}

// withoutLocalOnly 去掉只写本地的字段；整个字段要去掉时 ok=false
func withoutLocalOnly(a slog.Attr) (slog.Attr, bool) {
	if _, local := localOnlyKeys[a.Key]; local {
		return slog.Attr{}, false
	}
	if v := a.Value.Resolve(); v.Kind() == slog.KindGroup {
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(withoutLocalOnlyAttrs(v.Group())...)}, true
	}
	return a, true
}

func withoutLocalOnlyAttrs(attrs []slog.Attr) []slog.Attr {
	kept := make([]slog.Attr, 0, len(attrs))
	for _, a := range attrs {
		if a, ok := withoutLocalOnly(a); ok {
			kept = append(kept, a)
		}
	}
	return kept
}
