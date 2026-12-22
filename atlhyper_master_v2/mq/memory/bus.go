// atlhyper_master_v2/mq/memory/bus.go
// MemoryBus 内存消息队列实现
package memory

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/mq/contract"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/command"
)

var log = logger.Module("MemoryBus")

// MemoryBus 内存消息队列
type MemoryBus struct {
	// 指令队列
	queues   map[string]*commandQueue
	queuesMu sync.RWMutex

	// 指令状态（全局，用于查询）
	commands   map[string]*command.Status
	commandsMu sync.RWMutex

	// 指令结果等待者（用于同步等待）
	commandWaiters   map[string]chan waitOutcome
	commandWaitersMu sync.Mutex

	// 生命周期
	stopCh chan struct{}

	// 边界：队列长度上限、空闲空队列的保留时间、未完成状态记录的保留上限
	maxQueueLen    int
	idleQueueTTL   time.Duration
	staleStatusTTL time.Duration
}

// waitOutcome 等到了什么：结果，或不会再有结果的原因（被撤回）
type waitOutcome struct {
	result *command.Result
	err    error
}

// commandQueue 单个集群的指令队列
type commandQueue struct {
	commands   []*command.Command
	waiting    chan struct{} // 通知等待者
	mu         sync.Mutex
	lastActive time.Time // 最近一次入队或被取的时间（受 mu 保护）
}

// FinishedRetention 已完成的指令状态（结论；没人取走的结果连同输出）在内存里保留多久
const FinishedRetention = 5 * time.Minute

const (
	defaultMaxQueueLen    = 1000
	defaultIdleQueueTTL   = 10 * time.Minute
	defaultStaleStatusTTL = time.Hour // 远长于任何一条指令的等待上限
)

// NewMemoryBus 创建 MemoryBus
func NewMemoryBus() *MemoryBus {
	return &MemoryBus{
		queues:         make(map[string]*commandQueue),
		commands:       make(map[string]*command.Status),
		commandWaiters: make(map[string]chan waitOutcome),
		stopCh:         make(chan struct{}),
		maxQueueLen:    defaultMaxQueueLen,
		idleQueueTTL:   defaultIdleQueueTTL,
		staleStatusTTL: defaultStaleStatusTTL,
	}
}

// Start 启动 MemoryBus
func (b *MemoryBus) Start() error {
	go b.cleanupLoop()
	log.Info("已启动")
	return nil
}

// Stop 停止 MemoryBus
func (b *MemoryBus) Stop() error {
	close(b.stopCh)
	log.Info("已停止")
	return nil
}

// queueKey 生成队列 key: clusterID:topic
func queueKey(clusterID, topic string) string {
	return clusterID + ":" + topic
}

// getOrCreateQueue 获取或创建队列
func (b *MemoryBus) getOrCreateQueue(clusterID, topic string) *commandQueue {
	key := queueKey(clusterID, topic)

	b.queuesMu.Lock()
	defer b.queuesMu.Unlock()

	if q, ok := b.queues[key]; ok {
		return q
	}
	q := &commandQueue{
		commands:   make([]*command.Command, 0),
		waiting:    make(chan struct{}, 1),
		lastActive: time.Now(),
	}
	b.queues[key] = q
	return q
}

// EnqueueCommand 入队指令到指定 topic
func (b *MemoryBus) EnqueueCommand(clusterID, topic string, cmd *command.Command) error {
	if err := contract.CheckTopic(topic); err != nil {
		return err
	}
	q := b.getOrCreateQueue(clusterID, topic)

	q.mu.Lock()
	if len(q.commands) >= b.maxQueueLen {
		q.mu.Unlock()
		return fmt.Errorf("%w: %s/%s 已有 %d 条", contract.ErrQueueFull, clusterID, topic, b.maxQueueLen)
	}
	if command.IsTelemetryQuery(cmd.Action) {
		if q.queuedQueries() >= contract.MaxQueuedQueries {
			q.mu.Unlock()
			return fmt.Errorf("%w: %s/%s 已排着 %d 条", contract.ErrQueryBacklogFull, clusterID, topic, contract.MaxQueuedQueries)
		}
		q.commands = append(q.commands, cmd)
	} else {
		q.insertAheadOfQueries(cmd)
	}
	q.lastActive = time.Now()
	q.mu.Unlock()

	// 记录指令状态
	b.commandsMu.Lock()
	b.commands[cmd.ID] = &command.Status{
		CommandID: cmd.ID,
		ClusterID: clusterID,
		Action:    cmd.Action,
		Status:    command.StatusPending,
		Issuer:    cmd.CreatedBy,
		CreatedAt: cmd.CreatedAt,
	}
	b.commandsMu.Unlock()

	q.notifyWaiting()

	log.Debug("指令已入队", "cmd", cmd.ID, "cluster", clusterID, "topic", topic)
	return nil
}

// notifyWaiting 叫醒一个在等指令的长轮询
func (q *commandQueue) notifyWaiting() {
	select {
	case q.waiting <- struct{}{}:
	default:
	}
}

// ReturnCommand 见 mq.Consumer：放回最前，不看队列上限（它本来就在队列里）
func (b *MemoryBus) ReturnCommand(clusterID, topic string, cmd *command.Command) error {
	if err := contract.CheckTopic(topic); err != nil {
		return err
	}
	q := b.getOrCreateQueue(clusterID, topic)
	q.mu.Lock()
	q.commands = slices.Insert(q.commands, 0, cmd)
	q.lastActive = time.Now()
	q.mu.Unlock()
	b.updateCommandStatus(cmd.ID, command.StatusPending)
	q.notifyWaiting()
	return nil
}

// queuedQueries 排着的观测查询条数（调用方持有 q.mu）
func (q *commandQueue) queuedQueries() int {
	n := 0
	for _, c := range q.commands {
		if command.IsTelemetryQuery(c.Action) {
			n++
		}
	}
	return n
}

// insertAheadOfQueries 操作插在第一条排着的观测查询前面（操作之间仍先来先取；调用方持有 q.mu）
func (q *commandQueue) insertAheadOfQueries(cmd *command.Command) {
	at := len(q.commands)
	for i, c := range q.commands {
		if command.IsTelemetryQuery(c.Action) {
			at = i
			break
		}
	}
	q.commands = slices.Insert(q.commands, at, cmd)
}

// WaitCommand 等待指定 topic 的指令（长轮询）
func (b *MemoryBus) WaitCommand(ctx context.Context, clusterID, topic string, timeout time.Duration) (*command.Command, error) {
	if err := contract.CheckTopic(topic); err != nil {
		return nil, err
	}
	q := b.getOrCreateQueue(clusterID, topic)

	// 先检查是否有待处理的指令
	q.mu.Lock()
	q.lastActive = time.Now()
	if len(q.commands) > 0 {
		cmd := q.commands[0]
		q.commands = q.commands[1:]
		q.mu.Unlock()

		// 更新状态
		b.updateCommandStatus(cmd.ID, command.StatusRunning)
		return cmd, nil
	}
	q.mu.Unlock()

	// 没有指令，等待
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, nil // 超时，返回 nil
	case <-q.waiting:
		// 有新指令
		q.mu.Lock()
		if len(q.commands) > 0 {
			cmd := q.commands[0]
			q.commands = q.commands[1:]
			q.mu.Unlock()
			b.updateCommandStatus(cmd.ID, command.StatusRunning)
			return cmd, nil
		}
		q.mu.Unlock()
		return nil, nil
	}
}

// updateCommandStatus 更新指令状态
func (b *MemoryBus) updateCommandStatus(cmdID, status string) {
	b.commandsMu.Lock()
	defer b.commandsMu.Unlock()

	if cs, ok := b.commands[cmdID]; ok {
		cs.Status = status
		switch status {
		case command.StatusRunning:
			now := time.Now()
			cs.StartedAt = &now
		case command.StatusPending:
			cs.StartedAt = nil
		}
	}
}

// Tracked 见 mq.Consumer
func (b *MemoryBus) Tracked(cmdID string) (string, bool) {
	b.commandsMu.RLock()
	defer b.commandsMu.RUnlock()
	cs, ok := b.commands[cmdID]
	if !ok {
		return "", false
	}
	return cs.Action, true
}

// AckCommand 见 mq.Consumer
func (b *MemoryBus) AckCommand(clusterID, cmdID string, result *command.Result) (*command.Result, error) {
	b.commandsMu.Lock()

	cs, ok := b.commands[cmdID]
	if !ok {
		b.commandsMu.Unlock()
		return result, nil
	}
	if clusterID != "" && cs.ClusterID != "" && cs.ClusterID != clusterID {
		b.commandsMu.Unlock()
		return nil, command.ErrNotOwnedByCluster
	}
	if cs.Result != nil {
		// 已经有结果：同一条结果重复回报以第一次为准，不改状态、不再唤醒（等待方可能已取走并释放了输出）
		kept := cs.Result
		b.commandsMu.Unlock()
		log.Debug("重复回报的结果已忽略", "cmd", cmdID, "kept_success", kept.Success, "reported_success", result.Success)
		return kept, nil
	}

	now := time.Now()
	cs.FinishedAt = &now
	cs.Result = result

	if result.Success {
		cs.Status = command.StatusSuccess
	} else {
		cs.Status = command.StatusFailed
	}
	finalStatus := cs.Status

	b.commandsMu.Unlock()

	b.wakeWaiter(cmdID, waitOutcome{result: result})

	log.Debug("指令已完成", "cmd", cmdID, "status", finalStatus)
	return result, nil
}

// wakeWaiter 把等到的东西交给同步等待方（没有人在等时什么都不做）
func (b *MemoryBus) wakeWaiter(cmdID string, out waitOutcome) {
	b.commandWaitersMu.Lock()
	defer b.commandWaitersMu.Unlock()
	if ch, ok := b.commandWaiters[cmdID]; ok {
		select {
		case ch <- out:
		default:
		}
		delete(b.commandWaiters, cmdID)
	}
}

// WithdrawCommand 见 mq.Producer
func (b *MemoryBus) WithdrawCommand(cmdID string) {
	b.removeQueued(cmdID)
	b.commandsMu.Lock()
	if cs, ok := b.commands[cmdID]; ok {
		if cs.Result != nil {
			b.commandsMu.Unlock()
			return
		}
		now := time.Now()
		cs.Status, cs.StartedAt, cs.FinishedAt = command.StatusRevoked, nil, &now
	}
	b.commandsMu.Unlock()
	b.wakeWaiter(cmdID, waitOutcome{err: contract.ErrWithdrawn})
}

// GetCommandStatus 获取指令状态。
// 返回锁内复制的快照：回报结果时原记录会被就地改写，调用方在锁外读字段。
func (b *MemoryBus) GetCommandStatus(cmdID string) (*command.Status, error) {
	b.commandsMu.RLock()
	defer b.commandsMu.RUnlock()

	cs, ok := b.commands[cmdID]
	if !ok {
		return nil, nil
	}
	snapshot := *cs
	return &snapshot, nil
}

// WaitCommandResult 等待指令执行完成（同步等待）
// 阻塞直到 Agent 上报结果、超时、或 ctx 取消
func (b *MemoryBus) WaitCommandResult(ctx context.Context, cmdID string, timeout time.Duration) (*command.Result, error) {
	// 先登记等待，再查是否已完成：AckCommand 先写结果再唤醒等待方，
	// 这样结果不论在哪一刻到达，不是被下面的检查读到，就是唤醒这个 channel（不会丢唤醒）
	ch := make(chan waitOutcome, 1)

	b.commandWaitersMu.Lock()
	b.commandWaiters[cmdID] = ch
	b.commandWaitersMu.Unlock()

	// 确保清理
	defer func() {
		b.commandWaitersMu.Lock()
		delete(b.commandWaiters, cmdID)
		b.commandWaitersMu.Unlock()
	}()

	b.commandsMu.RLock()
	if cs, ok := b.commands[cmdID]; ok && (cs.Result != nil || cs.Status == command.StatusRevoked) {
		result := cs.Result
		b.commandsMu.RUnlock()
		if result == nil {
			return nil, contract.ErrWithdrawn
		}
		b.releaseOutput(cmdID)
		return result, nil
	}
	b.commandsMu.RUnlock()

	// 等待结果、超时、或 ctx 取消
	select {
	case out := <-ch:
		if out.err != nil {
			return nil, out.err
		}
		b.releaseOutput(cmdID)
		return out.result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(timeout):
		if b.removeQueued(cmdID) {
			b.updateCommandStatus(cmdID, command.StatusTimeout)
			return nil, contract.ErrNotDelivered
		}
		return nil, contract.ErrWaitTimeout
	}
}

// releaseOutput 结果已交给同步等待方：状态里换成不含输出的结论（换指针，不改已交出去的那份），
// 大的输出不再跟着状态留到保留期满
func (b *MemoryBus) releaseOutput(cmdID string) {
	b.commandsMu.Lock()
	defer b.commandsMu.Unlock()
	if cs, ok := b.commands[cmdID]; ok && cs.Result != nil && cs.Result.Output != "" {
		meta := cs.Result.Metadata()
		cs.Result = &meta
	}
}

// removeQueued 还在队列里（没被 Agent 取走）的指令拿掉；已取走的返回 false。
// 查找与移除在队列锁内完成，与取指令互斥：不会出现「拿掉了、Agent 也拿到了」
func (b *MemoryBus) removeQueued(cmdID string) bool {
	b.queuesMu.RLock()
	queues := make([]*commandQueue, 0, len(b.queues))
	for _, q := range b.queues {
		queues = append(queues, q)
	}
	b.queuesMu.RUnlock()
	for _, q := range queues {
		q.mu.Lock()
		for i, c := range q.commands {
			if c.ID == cmdID {
				q.commands = append(q.commands[:i], q.commands[i+1:]...)
				q.mu.Unlock()
				return true
			}
		}
		q.mu.Unlock()
	}
	return false
}

// cleanupLoop 定期清理
func (b *MemoryBus) cleanupLoop() {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-b.stopCh:
			return
		case <-ticker.C:
			b.cleanup(time.Now())
		}
	}
}

// cleanup 清理三类东西：完成超过 5 分钟的状态记录；超过上限仍未完成的状态记录
// （结果再也不会来的指令）；空闲超过上限的空队列（任意集群 ID 的长轮询建出来的）
func (b *MemoryBus) cleanup(now time.Time) {
	b.commandsMu.Lock()
	for id, cs := range b.commands {
		switch {
		case cs.FinishedAt != nil && now.Sub(*cs.FinishedAt) > FinishedRetention:
			delete(b.commands, id)
		case cs.FinishedAt == nil && now.Sub(cs.CreatedAt) > b.staleStatusTTL:
			delete(b.commands, id)
		}
	}
	b.commandsMu.Unlock()

	b.queuesMu.Lock()
	for key, q := range b.queues {
		q.mu.Lock()
		idle := len(q.commands) == 0 && now.Sub(q.lastActive) > b.idleQueueTTL
		q.mu.Unlock()
		if idle {
			delete(b.queues, key)
		}
	}
	b.queuesMu.Unlock()
}
