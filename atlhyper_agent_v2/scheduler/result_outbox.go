package scheduler

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/model_v3/command"
)

// 会改集群的指令执行完，结果 Master 没存下（连不上、写不进库、升级中）时留着，按退避再报，存下为止。
// 只重报结果，⛔ 不重新执行指令；Master 按指令号落结果，多报几次是一样的。
// 只在内存里：Agent 重启就没了，Master 到时按结果未知处理。留的条数、时间、间隔都有上限。
const (
	outboxFirstDelay = 2 * time.Second
	outboxMaxDelay   = time.Minute
	outboxMaxAge     = 24 * time.Hour
	outboxMaxItems   = 500
	// outboxFlushTimeout 停机前把留着的再报一次，总共最多用多久
	outboxFlushTimeout = 5 * time.Second
)

// heldResult 留着的一条结果
type heldResult struct {
	result *command.Result
	heldAt time.Time
	nextAt time.Time     // 下一次什么时候再报
	delay  time.Duration // 这次失败后隔多久，逐次翻倍到上限
}

// resultOutbox 留着的结果，按留下的先后；零值可用
type resultOutbox struct {
	mu    sync.Mutex
	items []*heldResult
	added chan struct{}
}

// hold 留下一条；满了放下最早的一条
func (o *resultOutbox) hold(result *command.Result, now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.items) >= outboxMaxItems {
		log.Error("留着待报的指令结果太多，放下最早的一条（Master 之后按结果未知处理）", "command", o.items[0].result.CommandID, "limit", outboxMaxItems)
		o.items = o.items[1:]
	}
	o.items = append(o.items, &heldResult{result: result, heldAt: now, nextAt: now.Add(outboxFirstDelay), delay: outboxFirstDelay})
	select {
	case o.addedCh() <- struct{}{}:
	default:
	}
}

// addedCh 有新留下的一条时叫醒循环（调用方持有 mu）
func (o *resultOutbox) addedCh() chan struct{} {
	if o.added == nil {
		o.added = make(chan struct{}, 1)
	}
	return o.added
}

func (o *resultOutbox) size() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.items)
}

// untilNext 离最早该重报的一条还有多久；没有留着的为一小时（有新的会被叫醒）
func (o *resultOutbox) untilNext(now time.Time) time.Duration {
	o.mu.Lock()
	defer o.mu.Unlock()
	next := time.Hour
	for _, it := range o.items {
		next = min(next, max(it.nextAt.Sub(now), 0))
	}
	return next
}

// sendDue 到点的各报一次；报时不占锁
func (o *resultOutbox) sendDue(now time.Time, send func(*command.Result) error) {
	o.mu.Lock()
	var due []*heldResult
	for _, it := range o.items {
		if !it.nextAt.After(now) {
			due = append(due, it)
		}
	}
	o.mu.Unlock()
	for _, it := range due {
		o.settle(it, now, send(it.result))
	}
}

// settle 报过一次之后：存下了、再报也不会收、留太久的放下；其余隔更久再报
func (o *resultOutbox) settle(it *heldResult, now time.Time, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	switch {
	case err == nil:
		log.Info("留着的指令结果 Master 存下了", "command", it.result.CommandID, "heldFor", now.Sub(it.heldAt).Round(time.Second))
	case gateway.ResultRefusedForGood(err):
		log.Warn("留着的指令结果 Master 不会再收，放下", "command", it.result.CommandID, "err", err)
	case now.Sub(it.heldAt) >= outboxMaxAge:
		log.Error("指令结果留到上限仍没存下，放下（Master 按结果未知处理）", "command", it.result.CommandID, "err", err)
	default:
		it.delay = min(it.delay*2, outboxMaxDelay)
		it.nextAt = now.Add(it.delay)
		return
	}
	for i, x := range o.items {
		if x == it {
			o.items = append(o.items[:i], o.items[i+1:]...)
			return
		}
	}
}

// all 现在留着的全部
func (o *resultOutbox) all() []*heldResult {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]*heldResult(nil), o.items...)
}

// runOutboxLoop 留着的结果到点重报，随调度器结束
func (s *Scheduler) runOutboxLoop() {
	defer s.wg.Done()
	s.outbox.mu.Lock()
	added := s.outbox.addedCh()
	s.outbox.mu.Unlock()
	for {
		timer := time.NewTimer(s.outbox.untilNext(time.Now()))
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-added:
			timer.Stop()
		case <-timer.C:
		}
		s.outbox.sendDue(time.Now(), s.reportHeld)
	}
}

// reportHeld 重报一条留着的结果（有自己的超时）
func (s *Scheduler) reportHeld(result *command.Result) error {
	return s.reportOnce(s.ctx, result)
}

// flushOutbox 停机前把留着的再各报一次：调度器的 ctx 已取消，用自己的时限
func (s *Scheduler) flushOutbox() {
	ctx, cancel := context.WithTimeout(context.Background(), outboxFlushTimeout)
	defer cancel()
	now := time.Now()
	for _, it := range s.outbox.all() {
		if ctx.Err() != nil {
			break
		}
		s.outbox.settle(it, now, s.reportOnce(ctx, it.result))
	}
	if n := s.outbox.size(); n > 0 {
		log.Warn("停机时还有指令结果没报成，Master 之后按结果未知处理", "count", n)
	}
}

// keepUnreported 当场没报成的结果要不要留着：会改集群的指令、而且 Master 以后还可能收下时留着，返回 true
func (s *Scheduler) keepUnreported(cmd *command.Command, result *command.Result, err error) bool {
	if !command.IsWriteAction(cmd.Action) || gateway.ResultRefusedForGood(err) {
		return false
	}
	s.outbox.hold(result, time.Now())
	return true
}
