package clickhouse

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// 谁在用 ClickHouse：有人在等结果的（页面、AI 工具、方案经指令发的查询），与没人等的（定时刷新概览、自查）
type audience int

const (
	awaited    audience = iota // 有人在等
	background                 // 没人在等
)

const (
	// maxQueries 同时最多在 ClickHouse 上跑几条（两类合计）。ClickHouse 常由几套环境共用，这是给它的硬上限
	maxQueries = 5
	// awaitedShare 两类都在等空位时，有人在等的最多占几条：其余留给定时刷新，页面再忙概览也不会停。
	// 只有一类在等时它可以用满
	awaitedShare = 3
)

// querySlots 同时跑几条的名额。定时刷新一次摊开几十条，都直接去抢连接的话，页面的一条要等它们几乎全部跑完；
// 所以排队分两类，空出来的先给有人在等的
type querySlots struct {
	mu      sync.Mutex
	running [2]int
	waiting [2][]chan struct{} // 各自先来先得；拿到名额时关掉那一条
	alone   chan struct{}      // 有人要独占：不再放新的，在跑的都结束时关掉它
}

// errBusy 要独占，等不到在跑的都结束
var errBusy = errors.New("一直有查询在跑")

// takeAlone 不放新的查询，等在跑的都结束，最多等 wait；等到之后到 endAlone 为止只有自己。同一时刻只能有一个人要独占
func (s *querySlots) takeAlone(ctx context.Context, wait time.Duration) error {
	s.mu.Lock()
	idle := make(chan struct{})
	s.alone = idle
	if s.running[awaited]+s.running[background] == 0 {
		close(idle)
	}
	s.mu.Unlock()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-idle:
		return nil
	case <-timer.C:
		s.endAlone()
		return errBusy
	case <-ctx.Done():
		s.endAlone()
		return ctx.Err()
	}
}

func (s *querySlots) endAlone() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.alone = nil
	s.grant()
}

// acquire 等到名额；ctx 先结束时返回它的错误
func (s *querySlots) acquire(ctx context.Context, who audience) error {
	turn := make(chan struct{})
	s.mu.Lock()
	s.waiting[who] = append(s.waiting[who], turn)
	s.grant()
	s.mu.Unlock()
	select {
	case <-turn:
		return nil
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.Index(s.waiting[who], turn); i >= 0 {
		s.waiting[who] = slices.Delete(s.waiting[who], i, i+1)
	} else { // 刚好轮到了：还回去
		s.giveBack(who)
	}
	return ctx.Err()
}

func (s *querySlots) release(who audience) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.giveBack(who)
}

// giveBack 还一个名额（调用方持有 s.mu）
func (s *querySlots) giveBack(who audience) {
	s.running[who]--
	if s.alone != nil && s.running[awaited]+s.running[background] == 0 {
		close(s.alone)
	}
	s.grant()
}

// grant 把空着的名额给出去（调用方持有 s.mu）
func (s *querySlots) grant() {
	if s.alone != nil {
		return
	}
	for s.running[awaited]+s.running[background] < maxQueries {
		who := awaited
		if len(s.waiting[awaited]) == 0 || len(s.waiting[background]) > 0 && s.running[awaited] >= awaitedShare {
			who = background
		}
		if len(s.waiting[who]) == 0 {
			return
		}
		close(s.waiting[who][0])
		s.waiting[who] = s.waiting[who][1:]
		s.running[who]++
	}
}
