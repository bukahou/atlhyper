// atlhyper_master_v2/aiops/incident/write_queue.go
// 事件写入的重试队列
package incident

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

const (
	// maxPendingWrites 待重试写入的上限；超出时丢最旧的，存储长时间不可用也不会无限占内存
	maxPendingWrites = 1000
	// retryBackoff 一次暂时性失败之后，隔多久再碰数据库
	retryBackoff = 10 * time.Second
)

// pendingWrite 一步数据库写入。每步只做一件事，失败了可以单独重试。
type pendingWrite struct {
	describe string
	run      func(ctx context.Context) error
}

// queuedStep 队列里的一步：写库，或者（publish 为真）只把变化发给订阅者（见 AfterPendingWrites）。
// 「发出」排在它前面的写入都写成（或放弃）之后才跑；积压超上限被挤掉、停机时还没轮到，也照样跑（宁可库里没写上也要让人知道出了事）
type queuedStep struct {
	pendingWrite
	publish    bool
	enqueuedAt time.Time // 入队的时刻：积压时据此看最老一步等了多久
}

// submit 把若干步写入按顺序放进队列并尝试执行。
//
// 事件的状态只在内存里的状态机往前走；如果写库失败就丢弃，库里和页面上会一直停在旧状态。
// 所以写入一律先入队：
//   - 平时队列是空的，入队后立刻执行完，与直接写没有区别
//   - 写锁被占住（存储卡顿）时，失败的那步留在队首，其后的写入排在它后面，保持先后顺序
//   - 失败后的 retryBackoff 内不再尝试：每次尝试都要等满写锁超时，逐条去试会拖住整条快照处理
//   - 重试也不会成功的错误（约束冲突等）记日志后丢弃，不堵住后面的写入
func (s *Store) submit(ctx context.Context, writes ...pendingWrite) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	at := s.clock()
	steps := make([]queuedStep, len(writes))
	for i, w := range writes {
		steps[i] = queuedStep{pendingWrite: w, enqueuedAt: at}
	}
	s.enqueueLocked(ctx, steps...)
}

// setPending 换掉队列（拿着 writeMu 调）。改队列的都拿着两把锁：拿着 writeMu 的可以直接读，只看一眼积压的只拿 stateMu
func (s *Store) setPending(steps []queuedStep) {
	s.stateMu.Lock()
	s.pending = steps
	s.stateMu.Unlock()
}

// enqueueLocked 排进队列：超上限丢最旧的（其中的「发出」照样发出），再尝试执行。拿着 writeMu 调
func (s *Store) enqueueLocked(ctx context.Context, steps ...queuedStep) {
	s.setPending(append(s.pending, steps...))
	if overflow := len(s.pending) - maxPendingWrites; overflow > 0 {
		dropped := s.pending[:overflow]
		log.Error("待重试的事件写入超过上限，丢弃最旧的", "dropped", overflow, "limit", maxPendingWrites,
			"oldestWaited", s.clock().Sub(dropped[0].enqueuedAt).String())
		s.writeMetrics().countDropped(ctx, dropOverflow, countWrites(dropped))
		runPublishes(ctx, dropped)
		s.setPending(append([]queuedStep(nil), s.pending[overflow:]...))
	}
	s.flushLocked(ctx)
}

// AfterPendingWrites 排一步「发出」：此刻已排进队列的写入都写成（或放弃）之后调用 publish。
// 队列为空时立即调用（与直接调用没有区别）；存储卡住时等积压补上再调用，先后与入队顺序一致。
// publish 在写入锁内调用：只能做「放进队列」这类不阻塞、不回头写事件库的事
func (s *Store) AfterPendingWrites(ctx context.Context, describe string, publish func()) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.enqueueLocked(ctx, queuedStep{publish: true, enqueuedAt: s.clock(), pendingWrite: pendingWrite{describe: describe, run: func(context.Context) error {
		publish()
		return nil
	}}})
}

// runPublishes 跑掉这些步骤里的「发出」（写入的那几步不再试）
func runPublishes(ctx context.Context, steps []queuedStep) {
	for _, step := range steps {
		if step.publish {
			log.Error("事件变化在写库完成之前发出（积压的写入被丢弃）", "step", step.describe)
			_ = step.run(ctx)
		}
	}
}

// FlushPending 重试队列里积压的写入。由引擎在每份快照到来时调用；队列为空时没有开销。
// 有别的协程正拿着写入锁时直接返回、不等：它写完自己那几步之前会把排在前面的积压一起写掉
func (s *Store) FlushPending(ctx context.Context) {
	if !s.writeMu.TryLock() {
		return
	}
	defer s.writeMu.Unlock()
	s.flushLocked(ctx)
}

// FlushPendingBeforeExit 停机前最后一次补写：不看退避期，真的去写一次（存储刚恢复时，退避期里的积压也能写进去）。
// 仍没写进去的写入丢弃（队列只在内存里；其中的复发另记在复发日志里，下次启动补写），排着的「发出」照样发出；返回丢弃的写入（给调用方留痕）
func (s *Store) FlushPendingBeforeExit(ctx context.Context) []string {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !s.retryAfter.IsZero() {
		s.retryAfter = s.clock()
	}
	s.flushLocked(ctx)
	var left []string
	for _, w := range s.pending {
		if !w.publish {
			left = append(left, w.describe)
		}
	}
	s.writeMetrics().countDropped(ctx, dropExit, len(left))
	runPublishes(ctx, s.pending)
	s.setPending(nil)
	return left
}

// SetClock 换掉重试退避用的时钟（测试用）；须在写入开始之前调用
func (s *Store) SetClock(now func() time.Time) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.now = now
}

// PendingWrites 当前积压的写入步数（排着的「发出」不算）
func (s *Store) PendingWrites() int {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return countWrites(s.pending)
}

// BacklogAge 队列里最老一步已经等了多久；没有积压为 0
func (s *Store) BacklogAge() time.Duration {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if len(s.pending) == 0 {
		return 0
	}
	return s.now().Sub(s.pending[0].enqueuedAt)
}

// clock 当前时刻（可替换的时钟）
func (s *Store) clock() time.Time {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.now()
}

// writeMetrics 当前的指标（见 ExportMetrics）
func (s *Store) writeMetrics() writeMetrics {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.metrics
}

// countWrites 这些步骤里写库的步数（「发出」不算）
func countWrites(steps []queuedStep) int {
	n := 0
	for _, step := range steps {
		if !step.publish {
			n++
		}
	}
	return n
}

func (s *Store) flushLocked(ctx context.Context) {
	if s.clock().Before(s.retryAfter) {
		return
	}
	hadBacklog := !s.retryAfter.IsZero()

	for len(s.pending) > 0 {
		write := s.pending[0]
		err := write.run(ctx)
		if err != nil && database.IsTransientWriteError(err) {
			s.retryAfter = s.clock().Add(retryBackoff)
			log.Warn("事件写入暂时失败，稍后重试", "write", write.describe, "pending", len(s.pending),
				"oldestWaited", s.clock().Sub(write.enqueuedAt).String(), "err", err)
			return
		}
		if err != nil {
			log.Error("事件写入失败，已放弃", "write", write.describe, "err", err)
			s.writeMetrics().countDropped(ctx, dropRejected, 1)
		}
		s.setPending(s.pending[1:])
	}

	if hadBacklog {
		log.Info("积压的事件写入已全部补上")
	}
	s.retryAfter = time.Time{}
	s.setPending(nil)
}
