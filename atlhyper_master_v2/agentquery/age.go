package agentquery

import (
	"context"
	"sync"
	"time"
)

type ageKey struct{}

// Age 一次请求里用到的查询结果是几点查的：同一份结果会在一段时间里复用，页面写的「截至」要按它、不按现在
type Age struct {
	mu     sync.Mutex
	oldest time.Time
}

// TrackAge 用返回的 ctx 经 Runner 取的结果，时刻都记进 Age
func TrackAge(ctx context.Context) (context.Context, *Age) {
	a := &Age{}
	return context.WithValue(ctx, ageKey{}, a), a
}

// noteAge 记下一份结果是几点查的（ctx 里没有 Age 时什么都不做）
func noteAge(ctx context.Context, at time.Time) {
	a, _ := ctx.Value(ageKey{}).(*Age)
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.oldest.IsZero() || at.Before(a.oldest) {
		a.oldest = at
	}
}

// Or 用到的结果里最早的一份是几点查的；一份都没用到时为 now
func (a *Age) Or(now time.Time) time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.oldest.IsZero() {
		return now
	}
	return a.oldest
}
