package toolkit

import (
	"context"
	"sync"
)

// Run 一次调查（一次深度分析或复盘起草、对话里的一轮提问）里各次工具调用共用的东西，如读代码的调用上限。
// 由发起这一次的入口建一份放进 Caller，底座照抄进每次调用的 Invocation
type Run struct {
	mu     sync.Mutex
	values map[any]any
}

// NewRun 一次调查开始时建一份
func NewRun() *Run { return &Run{values: map[any]any{}} }

// Shared 这一次调查里 key 对应的那一份：第一次用到时由 create 建，之后各次调用拿到同一份。
// r 为 nil（入口没建）时每次都新建：上限只管这一次调用
func (r *Run) Shared(key any, create func() any) any {
	if r == nil {
		return create()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if v, ok := r.values[key]; ok {
		return v
	}
	v := create()
	r.values[key] = v
	return v
}

// RunShared 从这次调用的 Invocation 取这一次调查共用的那一份（见 Run.Shared）；ctx 里没有 Invocation 时新建
func RunShared(ctx context.Context, key any, create func() any) any {
	inv, ok := InvocationFrom(ctx)
	if !ok {
		return create()
	}
	return inv.Run.Shared(key, create)
}
