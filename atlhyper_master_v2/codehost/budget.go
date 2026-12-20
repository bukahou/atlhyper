package codehost

import (
	"context"
	"sync/atomic"
)

type budgetKey struct{}

type callBudget struct {
	limit int32
	used  atomic.Int32
}

// WithCallBudget 这一次请求（打开一种错误的代码位置、一次调查）最多调用托管几次；缓存命中不算。
// 用完后再调用返回 ErrBudgetExhausted，⛔ 不发请求
func WithCallBudget(ctx context.Context, n int) context.Context {
	return context.WithValue(ctx, budgetKey{}, &callBudget{limit: int32(n)})
}

// CallsUsed 这一次请求已经调用了托管几次（没设上限时为 0）
func CallsUsed(ctx context.Context) int {
	if b, ok := ctx.Value(budgetKey{}).(*callBudget); ok {
		return int(min(b.used.Load(), b.limit))
	}
	return 0
}

// takeCall 记一次调用；超了上限返回 ErrBudgetExhausted
func takeCall(ctx context.Context) error {
	b, ok := ctx.Value(budgetKey{}).(*callBudget)
	if !ok {
		return nil
	}
	if b.used.Add(1) > b.limit {
		return ErrBudgetExhausted
	}
	return nil
}
