package accountmail

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"
)

const (
	// maxInBackground 同时在请求之外做的最多几件：发件服务器卡住时，不让它们越堆越多
	maxInBackground = 64
	// maxWaiting 等着开始的最多几件。等着的只占一个计时器，不占上面的位置
	maxWaiting = 1024
	// jobTimeout 一件最多做多久，与寄一封信的总时限相同
	jobTimeout = 30 * time.Second
	// minDelay、MaxDelay LaterUnhurried 随机等多久再开始
	minDelay = time.Second
	MaxDelay = 5 * time.Second
)

func unhurriedDelay() time.Duration { return minDelay + rand.N(MaxDelay-minDelay) }

// background 请求之外的几件事
type background struct {
	slots   chan struct{}
	waiting chan struct{}
	jobs    sync.WaitGroup
	delay   func() time.Duration
	// closing 停机了：等着的马上开始
	closing chan struct{}
	close   sync.Once
}

func newBackground(delay func() time.Duration) *background {
	return &background{slots: make(chan struct{}, maxInBackground), waiting: make(chan struct{}, maxWaiting), delay: delay, closing: make(chan struct{})}
}

// Later 把 job 放到请求之外做：请求不等它，也不随请求取消；ctx 里带着的东西照样在。
// 同时做的太多时这一件不做、只记日志：让请求排队等的话，回答的快慢就看得出后面有没有事要做
func (b *background) Later(ctx context.Context, what string, job func(ctx context.Context) error) {
	select {
	case b.slots <- struct{}{}:
	default:
		log.WarnContext(ctx, "请求之外的事太多，这一件没有做", "what", what, "max", maxInBackground)
		return
	}
	b.jobs.Go(func() { b.run(context.WithoutCancel(ctx), what, job) })
}

// LaterUnhurried 同 Later，随机等 1–5 秒再开始。给没登录也能叫来、做多少事看填的是谁的那种用：马上开始的话，
// 紧接着发来的请求要和它抢库，从那一个的快慢就看得出后面做了多少事
func (b *background) LaterUnhurried(ctx context.Context, what string, job func(ctx context.Context) error) {
	select {
	case b.waiting <- struct{}{}:
	default:
		log.WarnContext(ctx, "等着在请求之外做的事太多，这一件没有做", "what", what, "max", maxWaiting)
		return
	}
	detached := context.WithoutCancel(ctx)
	b.jobs.Go(func() {
		timer := time.NewTimer(b.delay())
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-b.closing:
		}
		b.slots <- struct{}{} // 不在请求里了，等得起
		<-b.waiting
		b.run(detached, what, job)
	})
}

// run 做一件；调用方已经占好位置
func (b *background) run(ctx context.Context, what string, job func(ctx context.Context) error) {
	defer func() { <-b.slots }()
	ctx, cancel := context.WithTimeout(ctx, jobTimeout)
	defer cancel()
	if err := job(ctx); err != nil {
		log.ErrorContext(ctx, "请求之外的事没做成", "what", what, "err", err)
	}
}

// Wait 等都做完；停止接请求之后调。还在等时候的不再等、马上做：已经对人说「寄出了」，而停机之后没有人能去量快慢。
// ctx 先结束时返回它的错误
func (b *background) Wait(ctx context.Context) error {
	b.close.Do(func() { close(b.closing) })
	done := make(chan struct{})
	go func() { b.jobs.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("还有 %d 件没做完: %w", len(b.waiting)+len(b.slots), ctx.Err())
	}
}
