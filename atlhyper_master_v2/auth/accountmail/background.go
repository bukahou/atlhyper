package accountmail

import (
	"context"
	"fmt"
	"sync"
	"time"
)

const (
	// maxInBackground 同时在请求之外做的最多几件：发件服务器卡住时，不让它们越堆越多
	maxInBackground = 64
	// jobTimeout 一件最多做多久，与寄一封信的总时限相同
	jobTimeout = 30 * time.Second
)

// background 请求之外的几件事
type background struct {
	slots chan struct{}
	jobs  sync.WaitGroup
}

func newBackground() *background { return &background{slots: make(chan struct{}, maxInBackground)} }

// Later 把 job 放到请求之外做：请求不等它，也不随请求取消；ctx 里带着的东西照样在。
// 同时做的太多时这一件不做、只记日志：让请求排队等的话，回答的快慢就看得出后面有没有事要做
func (b *background) Later(ctx context.Context, what string, job func(ctx context.Context) error) {
	select {
	case b.slots <- struct{}{}:
	default:
		log.WarnContext(ctx, "请求之外的事太多，这一件没有做", "what", what, "max", maxInBackground)
		return
	}
	detached := context.WithoutCancel(ctx)
	b.jobs.Go(func() {
		defer func() { <-b.slots }()
		ctx, cancel := context.WithTimeout(detached, jobTimeout)
		defer cancel()
		if err := job(ctx); err != nil {
			log.ErrorContext(ctx, "请求之外的事没做成", "what", what, "err", err)
		}
	})
}

// Wait 等进行中的都做完；停止接请求之后调。ctx 先结束时返回它的错误
func (b *background) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() { b.jobs.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("还有 %d 件没做完: %w", len(b.slots), ctx.Err())
	}
}
