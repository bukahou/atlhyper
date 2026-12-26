// atlhyper_master_v2/aiops/statemachine/machine.go
// 状态机管理器：以主体为键管理事件的状态，每次变化交给 TransitionHandler
package statemachine

import (
	"context"
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("AIOps.SM")

// TransitionHandler 接收状态机产生的每一次事件变化。
//
// 由引擎实现（落库 + 发给订阅者），状态机因此不依赖 incident.Store。分两步：变化发生的当下只记内存，读写库的都在出锁之后。
type TransitionHandler interface {
	// NoteTransition 变化发生的当下、拿着这个集群的锁时调：只改处理方自己的内存、给变化补上标记；⛔ 不读写库、不回调状态机
	NoteTransition(transition *aiops.IncidentTransition)
	// OnTransition 出锁之后调，可以读写库、可以读状态机（⛔ 不要在里面让状态机再产生变化：同一个集群的变化正由它在交）。
	// 同一个集群的各次变化按发生的先后、一条做完再来下一条；不同集群的可能同时来。
	// risk 是触发本次变化的那一轮主体风险；关闭类变化（观察期满、失联）没有对应的评估，risk 为 nil
	OnTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk)
}

// 转换条件的阈值与持续时间
const (
	riskRaised    = 0.2               // 高于它：健康 → 警告、恢复观察 → 警告（复发）
	riskEscalated = 0.5               // 高于它：警告 → 事件中
	riskCleared   = aiops.RiskCleared // 低于它：警告 / 事件中 → 恢复观察

	raisedHold          = 2 * time.Minute  // 建事件，以及没升级过的事件复发
	escalatedHold       = 5 * time.Minute  // 升级
	warningClearedHold  = 5 * time.Minute  // 警告 → 恢复观察
	incidentClearedHold = 10 * time.Minute // 事件中 → 恢复观察

	// 恢复观察期：期满且期间没有复发才关闭。升级过的事件观察得更久（规则只在 aiops.ObservationPeriodOf 一处）
	observationEscalated      = aiops.ObservationEscalated
	observationNeverEscalated = aiops.ObservationNeverEscalated

	// goneHold 主体连续不在评估里多久才认定对象已删除
	goneHold = 2 * time.Minute

	// evidenceGapTolerance 一个主体的依据断了多久以内还算连续：超过它，正在计的保持期（含认定删除的计时）从依据回来那一轮重新计。
	// 依据：快照 10 秒一份；服务列表缓存 30 秒，一次查询失败要到下一个缓存周期才有新读数（两次新读数最多相隔约 80 秒）；
	// Agent 一类资源连续失败最多沿用 6 轮（60 秒）。取 90 秒：容得下一次失败，又短于最短的保持期（2 分钟）
	evidenceGapTolerance = 90 * time.Second

	// occurrenceWindow 「近 24 小时发生次数」的窗口
	occurrenceWindow = 24 * time.Hour
)

// StateMachine 状态机管理器。条目按集群分开，各有各的锁（clusterEntries）：一个集群在评估、在落库时，别的集群的评估、
// 页面的读取都不等它。
//
// 跨集群怎么读：没有「所有集群同一刻」的读法。要看几个集群的（事件列表逐条问 ClearingOf、EvidenceGapsOf，检查关闭）
// 逐个集群拿锁，各集群给出的是各自读到那一刻的样子
type StateMachine struct {
	// mu 只管 clusters 这张表与装配时设的几项；拿着它不去拿哪个集群的锁
	mu            sync.RWMutex
	clusters      map[string]*clusterEntries
	handler       TransitionHandler
	newIncidentID func(now time.Time) string
	now           func() time.Time // 可替换的时钟，测试用它模拟时间流逝
	// expected 这一起是不是计划内的中断、确认恢复后能不能关；nil = 都不是
	expected func(incidentID string) (isExpected, closable bool)
	// plan 要开的这一起是不是计划内的中断；nil = 都不是
	plan PlanLookup

	// background 别的集群的变化在后台交（deliverEach）
	background sync.WaitGroup
}

// Opening 要开的一起事件（或恢复观察中又出的一次问题）
type Opening struct {
	ClusterID, SubjectKey string
	Onset, At             time.Time // 开始超过门槛的时刻、现在
	Risk                  *aiops.SubjectRisk
}

// PlanLookup 要开的这一起是不是计划内的中断；不是为 nil。改条目之前、没拿着锁时问（可以读库）
type PlanLookup func(ctx context.Context, o Opening) *aiops.ExpectedInterruption

// NewStateMachine 创建状态机。newIncidentID 在建事件时分配事件号（由事件存储一侧提供）
func NewStateMachine(handler TransitionHandler, newIncidentID func(now time.Time) string) *StateMachine {
	return &StateMachine{
		clusters:      map[string]*clusterEntries{},
		handler:       handler,
		newIncidentID: newIncidentID,
		now:           time.Now,
	}
}

// SetClock 换掉状态机的时钟（引擎一级的测试用它让持续时间走完）；须在评估开始之前调用
func (sm *StateMachine) SetClock(now func() time.Time) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.now = now
}

// SetExpected 接上计划内的中断：哪几起是、要开的这一起是不是；须在评估开始之前调用
func (sm *StateMachine) SetExpected(state func(incidentID string) (isExpected, closable bool), plan PlanLookup) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.expected, sm.plan = state, plan
}

// Now 状态机的时钟
func (sm *StateMachine) Now() time.Time { return sm.clock() }

// refreshExpected 取一次这一起现在是不是计划内的（每次评估、每次检查关闭之前）
func (sm *StateMachine) refreshExpected(entry *aiops.StateMachineEntry) {
	entry.Expected, entry.ExpectedClosable = false, false
	if expected, _ := sm.hooks(); expected != nil && entry.IncidentID != "" {
		entry.Expected, entry.ExpectedClosable = expected(entry.IncidentID)
	}
}

// GetEntry 指定主体的状态机条目（副本，之后的变化不会反映进来；没有时为 nil）。
// 状态机自己的那一份只在锁内读写，不交出去：恢复检查与评估在不同的协程里改它
func (sm *StateMachine) GetEntry(clusterID, subjectKey string) *aiops.StateMachineEntry {
	c := sm.peek(clusterID)
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry := c.entries[subjectKey]
	if entry == nil {
		return nil
	}
	snapshot := *entry
	return &snapshot
}

// EvidenceGapsOf 这起事件的主体这一轮所依据、采集断了的来源（副本）；条目不是这起事件或没有缺口时为 nil
func (sm *StateMachine) EvidenceGapsOf(clusterID, subjectKey, incidentID string) []aiops.EvidenceGap {
	c := sm.peek(clusterID)
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry := c.entries[subjectKey]
	if entry == nil || entry.IncidentID != incidentID || len(entry.EvidenceGaps) == 0 {
		return nil
	}
	return append([]aiops.EvidenceGap(nil), entry.EvidenceGaps...)
}

// ClearingOf 这起事件的风险是否已降到清除门槛以下、正在等清除保持期：回落的时刻与保持到哪一刻进入恢复观察。
// 条目不是这起事件、不在警告 / 事件中、或没在计这一项时 ok = false
func (sm *StateMachine) ClearingOf(clusterID, subjectKey, incidentID string) (since, confirmAt time.Time, ok bool) {
	c := sm.peek(clusterID)
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry := c.entries[subjectKey]
	if entry == nil || entry.IncidentID != incidentID || entry.ConditionMetSince == 0 || entry.ConditionTarget != aiops.StateRecovery {
		return time.Time{}, time.Time{}, false
	}
	if entry.CurrentState != aiops.StateWarning && entry.CurrentState != aiops.StateIncident {
		return time.Time{}, time.Time{}, false
	}
	// 保持多久与评估时同一条规则：风险为 0 时这一状态的出口就是进入恢复观察那一项
	cond := matchExitCondition(entry, 0, sm.clock())
	if cond == nil || cond.to != aiops.StateRecovery {
		return time.Time{}, time.Time{}, false
	}
	since = time.Unix(entry.ConditionMetSince, 0)
	return since, since.Add(cond.minDuration), true
}

// ActiveIncidents 某个集群里处于警告 / 事件中的条目（副本，按主体键排序）
func (sm *StateMachine) ActiveIncidents(clusterID string) []aiops.StateMachineEntry {
	c := sm.peek(clusterID)
	c.mu.RLock()
	defer c.mu.RUnlock()
	var active []aiops.StateMachineEntry
	for _, entry := range c.entries {
		if entry.IncidentID == "" {
			continue
		}
		if entry.CurrentState == aiops.StateWarning || entry.CurrentState == aiops.StateIncident {
			active = append(active, *entry)
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].SubjectKey < active[j].SubjectKey })
	return active
}

// RestoreEntry 从外部注入状态机条目（启动恢复用）
func (sm *StateMachine) RestoreEntry(entry *aiops.StateMachineEntry) {
	c := sm.clusterOf(entry.ClusterID)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[entry.SubjectKey] = entry
}

// CheckRecoveryToStable 关闭观察期已满的事件。
// 条件：进入恢复观察期满（升级过 48 小时，没升级过 6 小时）且期间没有复发
// （复发会离开恢复观察并清空 RecoveryStartedAt）。
//
// 计时用 RecoveryStartedAt 而不是 ConditionMetSince：观察期内主体仍在每轮被评估，
// 而评估在「没有出口条件满足」时会把 ConditionMetSince 清零。
func (sm *StateMachine) CheckRecoveryToStable(ctx context.Context) { sm.closeRecovered(ctx, "") }

// CloseRecovered 同 CheckRecoveryToStable，在一个集群的评估里调：只等这个集群的关闭交完，别的集群的在后台交
func (sm *StateMachine) CloseRecovered(ctx context.Context, clusterID string) {
	sm.closeRecovered(ctx, clusterID)
}

func (sm *StateMachine) closeRecovered(ctx context.Context, waitFor string) {
	changed, now := map[string]*clusterEntries{}, sm.clock()
	for clusterID, c := range sm.allClusters() {
		if sm.closeRecoveredIn(ctx, clusterID, c, now) {
			changed[clusterID] = c
		}
	}
	sm.deliverEach(changed, waitFor)
}

// closeRecoveredIn 关闭一个集群里观察期已满的（只改内存、把变化排好），返回有没有关
func (sm *StateMachine) closeRecoveredIn(ctx context.Context, clusterID string, c *clusterEntries, now time.Time) (closed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, subjectKey := range sortedKeys(c.entries) {
		entry := c.entries[subjectKey]
		if entry.CurrentState != aiops.StateRecovery {
			continue
		}
		sm.refreshExpected(entry)
		if entry.Expected && !entry.ExpectedClosable {
			continue // 计划内的中断：来源说还不能关（没复查过，或时段没结束）
		}
		if entry.RecoveryStartedAt == 0 {
			// 恢复时刻未知（重启后时间线里查不到）：从现在起计
			entry.RecoveryStartedAt = now.Unix()
			continue
		}
		if now.Sub(time.Unix(entry.RecoveryStartedAt, 0)) < observationPeriod(entry) {
			continue
		}

		sm.close(ctx, c, entry, aiops.TransitionClosed, now)
		closed = true
		log.Info("事件已关闭（观察期满）", "cluster", clusterID, "subject", subjectKey, "incident", entry.IncidentID)
	}
	return closed
}

// NoteNewEvidence 一起在进行的事件见到了开立之后的新依据（被连带的对象变多，含对外的探测失败）：
// 记在它的条目上，低流量服务的失败信号撑着的事件据此可以升级（见 escalationBacked）。不在进行中的不记
func (sm *StateMachine) NoteNewEvidence(clusterID, incidentID string) {
	c := sm.peek(clusterID)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, entry := range c.entries {
		if entry.IncidentID == incidentID && isOpen(entry) {
			entry.NewEvidenceSinceOpen = true
			return
		}
	}
}

// CleanupStaleEntries 清理长时间没有被评估的条目。
// 主体从集群消失（对象已删除）或 Agent 断连后，条目不会再被 Evaluate 触达；
// 带着事件的按「失联」关闭，与观察期满的关闭区分开。
func (sm *StateMachine) CleanupStaleEntries(ctx context.Context, staleThreshold time.Duration) {
	changed, now := map[string]*clusterEntries{}, sm.clock()
	for clusterID, c := range sm.allClusters() {
		if sm.cleanupStaleIn(ctx, clusterID, c, staleThreshold, now) {
			changed[clusterID] = c
		}
	}
	sm.deliverEach(changed, "")
}

// cleanupStaleIn 清理一个集群里失联的（只改内存、把变化排好），返回有没有关
func (sm *StateMachine) cleanupStaleIn(ctx context.Context, clusterID string, c *clusterEntries, staleThreshold time.Duration, now time.Time) (closed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, subjectKey := range sortedKeys(c.entries) {
		entry := c.entries[subjectKey]
		if entry.LastEvaluatedAt == 0 {
			continue
		}
		if now.Sub(time.Unix(entry.LastEvaluatedAt, 0)) <= staleThreshold {
			continue
		}
		if entry.IncidentID == "" {
			delete(c.entries, subjectKey) // 一直健康、没有事件的主体：只清条目
			continue
		}

		sm.close(ctx, c, entry, aiops.TransitionClosedStale, now)
		closed = true
		log.Info("事件已关闭（失联）", "cluster", clusterID, "subject", subjectKey, "incident", entry.IncidentID)
	}
	return closed
}

// close 关闭条目上的事件并删除条目
func (sm *StateMachine) close(ctx context.Context, c *clusterEntries, entry *aiops.StateMachineEntry, kind aiops.TransitionKind, now time.Time) {
	from := entry.CurrentState
	entry.CurrentState = aiops.StateStable
	sm.emit(ctx, c, kind, entry, from, nil, now)
	delete(c.entries, entry.SubjectKey)
}

// observationPeriod 恢复观察期的长度
func observationPeriod(entry *aiops.StateMachineEntry) time.Duration {
	return aiops.ObservationPeriodOf(database.IncidentSourceDetected, entry.ReachedIncident, entry.Expected)
}

// getOrCreate 获取或创建状态机条目
func (c *clusterEntries) getOrCreate(clusterID, subjectKey string) *aiops.StateMachineEntry {
	entry, ok := c.entries[subjectKey]
	if !ok {
		entry = newEntry(clusterID, subjectKey)
		c.entries[subjectKey] = entry
	}
	return entry
}

// OpenIncidentOf 这个主体在状态机里还没结束的事件（警告、事件中、恢复观察）；没有为空串
func (sm *StateMachine) OpenIncidentOf(clusterID, subjectKey string) string {
	c := sm.peek(clusterID)
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry := c.entries[subjectKey]
	if entry == nil {
		return ""
	}
	switch entry.CurrentState {
	case aiops.StateWarning, aiops.StateIncident, aiops.StateRecovery:
		return entry.IncidentID
	}
	return ""
}

// OpenSubjects 这个集群里还有没结束事件的主体（警告、事件中、恢复观察）
func (sm *StateMachine) OpenSubjects(clusterID string) []string {
	c := sm.peek(clusterID)
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []string
	for subjectKey, entry := range c.entries {
		if entry.IncidentID == "" {
			continue
		}
		switch entry.CurrentState {
		case aiops.StateWarning, aiops.StateIncident, aiops.StateRecovery:
			out = append(out, subjectKey)
		}
	}
	return out
}
