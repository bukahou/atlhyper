// atlhyper_master_v2/mq/memory/bus.go
// MemoryBus 内存消息队列实现
package memory

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/intake/mq/contract"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/command"
)

var log = logger.Module("MemoryBus")

// MemoryBus 内存消息队列
type MemoryBus struct {
	// 各集群排着的指令
	boxes   map[string]*mailbox
	boxesMu sync.RWMutex

	// 指令状态（全局，用于查询）
	commands   map[string]*command.Status
	commandsMu sync.RWMutex

	// 指令结果等待者（用于同步等待）
	commandWaiters   map[string]chan waitOutcome
	commandWaitersMu sync.Mutex

	// 生命周期
	stopCh chan struct{}

	// 边界：一条队列的长度上限、空闲空队列的保留时间、未完成状态记录的保留上限
	maxQueueLen    int
	idleQueueTTL   time.Duration
	staleStatusTTL time.Duration
}

// waitOutcome 等到了什么：结果，或不会再有结果的原因（被撤回）
type waitOutcome struct {
	result *command.Result
	err    error
}

// mailbox 一个集群排着的指令：每条队列（见 contract.QueueOf）各自先来先取
type mailbox struct {
	mu     sync.Mutex
	queues map[string][]*command.Command
	// arrived 有指令进来就关掉、换一条新的：在等的几条长轮询都醒来各看一遍（只发一个信号的话，叫醒的那条要是不取这一类，
	// 或同时来了两条，就有指令没人取）
	arrived    chan struct{}
	lastActive time.Time // 最近一次入队或来取的时间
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
		boxes:          make(map[string]*mailbox),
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

// box 这个集群的信箱，没有就建
func (b *MemoryBus) box(clusterID string) *mailbox {
	b.boxesMu.Lock()
	defer b.boxesMu.Unlock()
	m, ok := b.boxes[clusterID]
	if !ok {
		m = &mailbox{queues: map[string][]*command.Command{}, arrived: make(chan struct{}), lastActive: time.Now()}
		b.boxes[clusterID] = m
	}
	return m
}

// EnqueueCommand 入队指令到指定 topic
func (b *MemoryBus) EnqueueCommand(clusterID, topic string, cmd *command.Command) error {
	if err := contract.CheckTopic(topic); err != nil {
		return err
	}
	// 先记状态再排队：一排进去就可能被取走、甚至已经回报了结果，那时状态要已经在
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
	if err := b.box(clusterID).put(contract.QueueOf(topic, cmd.Action), cmd, b.maxQueueLen); err != nil {
		b.commandsMu.Lock()
		delete(b.commands, cmd.ID)
		b.commandsMu.Unlock()
		return fmt.Errorf("%s/%s: %w", clusterID, topic, err)
	}
	log.Debug("指令已入队", "cmd", cmd.ID, "cluster", clusterID, "topic", topic)
	return nil
}

// put 排进一条队列并叫醒在等的。只读队列里内容读取插在第一条观测查询前面，观测查询排满时不入队（见 contract）
func (m *mailbox) put(queue string, cmd *command.Command, limit int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	q := m.queues[queue]
	if len(q) >= limit {
		return fmt.Errorf("%w: 已有 %d 条", contract.ErrQueueFull, limit)
	}
	at := len(q)
	if command.IsTelemetryQuery(cmd.Action) {
		if n := queuedQueries(q); n >= contract.MaxQueuedQueries {
			return fmt.Errorf("%w: 已排着 %d 条", contract.ErrQueryBacklogFull, n)
		}
	} else if i := slices.IndexFunc(q, func(c *command.Command) bool { return command.IsTelemetryQuery(c.Action) }); i >= 0 {
		at = i
	}
	m.insert(queue, at, cmd)
	return nil
}

// insert 插到一条队列的第 at 个并叫醒在等的（调用方持有 m.mu）
func (m *mailbox) insert(queue string, at int, cmd *command.Command) {
	m.queues[queue] = slices.Insert(m.queues[queue], at, cmd)
	m.lastActive = time.Now()
	close(m.arrived)
	m.arrived = make(chan struct{})
}

// take 按先后看这几条队列，取第一条；都空着时给出「有指令进来」的信号
func (m *mailbox) take(queues []string) (*command.Command, <-chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastActive = time.Now()
	for _, queue := range queues {
		if q := m.queues[queue]; len(q) > 0 {
			cmd := q[0]
			m.queues[queue] = slices.Delete(q, 0, 1)
			return cmd, nil
		}
	}
	return nil, m.arrived
}

// remove 拿掉还排着的一条；不在这里返回 false
func (m *mailbox) remove(cmdID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for queue, q := range m.queues {
		if i := slices.IndexFunc(q, func(c *command.Command) bool { return c.ID == cmdID }); i >= 0 {
			m.queues[queue] = slices.Delete(q, i, i+1)
			return true
		}
	}
	return false
}

// idle 一条都没排着、最近也没人来取
func (m *mailbox) idle(now time.Time, ttl time.Duration) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, q := range m.queues {
		if len(q) > 0 {
			return false
		}
	}
	return now.Sub(m.lastActive) > ttl
}

// queuedQueries 排着的观测查询条数
func queuedQueries(q []*command.Command) int {
	n := 0
	for _, c := range q {
		if command.IsTelemetryQuery(c.Action) {
			n++
		}
	}
	return n
}

// ReturnCommand 见 mq.Consumer：放回最前，不看队列上限（它本来就在队列里）
func (b *MemoryBus) ReturnCommand(clusterID, take string, cmd *command.Command) error {
	queue, err := contract.QueueToReturn(take, cmd.Action)
	if err != nil {
		return err
	}
	b.updateCommandStatus(cmd.ID, command.StatusPending)
	m := b.box(clusterID)
	m.mu.Lock()
	m.insert(queue, 0, cmd)
	m.mu.Unlock()
	return nil
}

// WaitCommand 见 mq.Consumer
func (b *MemoryBus) WaitCommand(ctx context.Context, clusterID, take string, timeout time.Duration) (*command.Command, error) {
	queues, err := contract.QueuesFor(take)
	if err != nil {
		return nil, err
	}
	m := b.box(clusterID)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		cmd, arrived := m.take(queues)
		if cmd != nil {
			b.updateCommandStatus(cmd.ID, command.StatusRunning)
			return cmd, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, nil // 等满了，返回 nil
		case <-arrived:
		}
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

	cs.Status = result.FinalStatus()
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
// 查找与移除在信箱的锁内完成，与取指令互斥：不会出现「拿掉了、Agent 也拿到了」
func (b *MemoryBus) removeQueued(cmdID string) bool {
	b.boxesMu.RLock()
	boxes := slices.Collect(maps.Values(b.boxes))
	b.boxesMu.RUnlock()
	return slices.ContainsFunc(boxes, func(m *mailbox) bool { return m.remove(cmdID) })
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

	b.boxesMu.Lock()
	maps.DeleteFunc(b.boxes, func(_ string, m *mailbox) bool { return m.idle(now, b.idleQueueTTL) })
	b.boxesMu.Unlock()
}
