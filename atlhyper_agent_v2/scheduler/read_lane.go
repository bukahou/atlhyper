package scheduler

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/model_v3/command"
)

// 只读指令的通道：互不相干的查询同时跑几条，不排成一串，也不挡会改集群的指令。上限由 Master 给（随响应）。
// 会改集群的指令始终由各话题的主循环一条一条做；这条通道自己再核对一次，拿到会改集群的不执行。
// Master 是旧版（不认识这种取法）时不开，只读指令照旧由主循环和别的一起一条一条做；隔一会儿再问一次

const (
	// readLaneRecheck Master 是旧版时，隔多久再问一次
	readLaneRecheck = time.Minute
	// readLaneCheckTimeout 问一次最多等多久
	readLaneCheckTimeout = 5 * time.Second
	// maxReadParallel 不论 Master 给多少，一条通道最多同时跑几条
	maxReadParallel = 8
)

// readLane 一个话题的只读通道
type readLane struct {
	topic string
	open  atomic.Bool // 开着：这个话题的只读指令由它取，主循环不取
	slots readSlots

	// 以下只由主循环读写
	nextCheck time.Time
}

// readSlots 同时跑几条的名额；上限会随 Master 的响应变。只有一个协程在占（通道的取指令循环）
type readSlots struct {
	mu    sync.Mutex
	limit int
	used  int
	freed chan struct{} // 有空出来的或上限变大了
}

func (s *readSlots) setLimit(n int) {
	s.mu.Lock()
	s.limit = min(max(n, 1), maxReadParallel)
	s.mu.Unlock()
	s.signal()
}

func (s *readSlots) signal() {
	select {
	case s.freed <- struct{}{}:
	default:
	}
}

// acquire 占一个名额；ctx 取消时返回 false
func (s *readSlots) acquire(ctx context.Context) bool {
	for {
		s.mu.Lock()
		if s.used < s.limit {
			s.used++
			s.mu.Unlock()
			return true
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return false
		case <-s.freed:
		}
	}
}

func (s *readSlots) release() {
	s.mu.Lock()
	s.used--
	s.mu.Unlock()
	s.signal()
}

func newReadLane(topic string) *readLane {
	l := &readLane{topic: topic}
	l.slots.freed = make(chan struct{}, 1)
	return l
}

// keepReadLane 通道没开着、又到了该问的时候：问 Master 能不能把只读指令分开取，能就开
func (s *Scheduler) keepReadLane(l *readLane) {
	if l.open.Load() || time.Now().Before(l.nextCheck) {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, readLaneCheckTimeout)
	limit, err := s.masterGw.CheckReads(ctx, l.topic)
	cancel()
	switch {
	case errors.Is(err, gateway.ErrReadsUnsupported):
		l.nextCheck = time.Now().Add(readLaneRecheck)
		return
	case err != nil:
		return // 连不上：主循环取指令同样会失败、按它的退避重试，下一轮再问
	}
	l.slots.setLimit(limit)
	l.open.Store(true)
	log.Info("只读指令分开取，可以同时跑几条", "topic", l.topic, "maxParallel", limit)
	s.wg.Add(1)
	go s.runReadLane(l)
}

// runReadLane 占到名额就取下一条，取到了放到后台跑，接着占下一个名额。Master 换回旧版时关掉通道
func (s *Scheduler) runReadLane(l *readLane) {
	defer s.wg.Done()
	defer l.open.Store(false)
	retry := newPollRetry(s.config.CommandPollInterval)
	for l.slots.acquire(s.ctx) {
		ctx, cancel := context.WithTimeout(s.ctx, s.config.CommandPollTimeout)
		resp, err := s.masterGw.PollReads(ctx, l.topic)
		cancel()
		if err != nil || !resp.HasCommand || resp.Command == nil {
			l.slots.release()
			if errors.Is(err, gateway.ErrReadsUnsupported) {
				log.Info("Master 不再支持把只读指令分开取，照旧一条一条取", "topic", l.topic)
				return
			}
			if err == nil && resp.MaxParallel > 0 {
				l.slots.setLimit(resp.MaxParallel)
			}
			if !retry.wait(s.ctx, l.topic+"（只读）", err) {
				return
			}
			continue
		}
		retry.reset()
		l.slots.setLimit(resp.MaxParallel)
		s.wg.Add(1)
		go func(cmd *command.Command) {
			defer s.wg.Done()
			defer l.slots.release()
			s.runRead(cmd)
		}(resp.Command)
	}
}

// runRead 执行一条只读指令并回报。会改集群的不在这里执行（会和别的指令同时写），回报没有执行
func (s *Scheduler) runRead(cmd *command.Command) {
	if command.RunsInParallel(cmd.Action) {
		s.executeAndReport(cmd)
		return
	}
	s.report(cmd, &command.Result{CommandID: cmd.ID, Code: command.CodeRejected, ExecutedAt: time.Now(),
		Error: fmt.Sprintf("%q 会改动集群或不认识，不能和别的指令同时执行，未执行", cmd.Action)}, 0)
}
