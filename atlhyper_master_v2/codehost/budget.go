package codehost

import (
	"context"
	"sync/atomic"
)

type budgetKey struct{}

// CallBudget 调用托管的次数上限（缓存命中不算）。可以套：里面一层（如打开一种错误的代码位置）用掉的，
// 同时记进外面一层（如一次调查），哪一层到了都不再发请求
type CallBudget struct {
	limit  int32
	used   atomic.Int32
	parent *CallBudget
}

// NewCallBudget 一个独立的上限（几次调用共用一份时用：WithSharedBudget 把同一个放进各次的 ctx）
func NewCallBudget(n int) *CallBudget { return &CallBudget{limit: int32(n)} }

// Used 这一份已经用了几次（不超过上限）
func (b *CallBudget) Used() int { return int(min(b.used.Load(), b.limit)) }

// Exhausted 这一份用完了
func (b *CallBudget) Exhausted() bool { return b.used.Load() >= b.limit }

// WithCallBudget 这一次请求（打开一种错误的代码位置、读一个片段）最多调用托管几次；缓存命中不算。
// ctx 里已有上限时套在它里面（两层都记）。用完后再调用返回 ErrBudgetExhausted，⛔ 不发请求
func WithCallBudget(ctx context.Context, n int) context.Context {
	return context.WithValue(ctx, budgetKey{}, &CallBudget{limit: int32(n), parent: budgetOf(ctx)})
}

// WithSharedBudget 把一份共用的上限放进 ctx（同一次调查里的各次工具调用共用一份）；b 为 nil 时 ctx 不变
func WithSharedBudget(ctx context.Context, b *CallBudget) context.Context {
	if b == nil {
		return ctx
	}
	return context.WithValue(ctx, budgetKey{}, b)
}

func budgetOf(ctx context.Context) *CallBudget {
	b, _ := ctx.Value(budgetKey{}).(*CallBudget)
	return b
}

// CallsUsed 这一次请求已经调用了托管几次（只算最里面一层；没设上限时为 0）
func CallsUsed(ctx context.Context) int {
	if b := budgetOf(ctx); b != nil {
		return b.Used()
	}
	return 0
}

// TakeCall 实现方在一次调用里要多发一次请求时先记上（第一次由缓存那一层记）；有一层用完了时返回 ErrBudgetExhausted，⛔ 不再发
func TakeCall(ctx context.Context) error { return takeCall(ctx) }

// takeCall 记一次调用（每一层都记）；有一层超了上限时这一次不算、返回 ErrBudgetExhausted
func takeCall(ctx context.Context) error {
	first := budgetOf(ctx)
	for b := first; b != nil; b = b.parent {
		if b.used.Add(1) > b.limit {
			for r := first; ; r = r.parent {
				r.used.Add(-1)
				if r == b {
					break
				}
			}
			return ErrBudgetExhausted
		}
	}
	return nil
}
