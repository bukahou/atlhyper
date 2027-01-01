// atlhyper_master_v2/aiops/statemachine/cluster_entries.go
// 各集群自己的条目、自己的锁，与变化出锁之后怎么交给处理方
package statemachine

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// clusterEntries 一个集群的条目与它还没交出去的变化。
//
// 锁怎么拿：
//   - mu 只管这个集群的内存，拿着它不读写库、不等别的协程：评估、检查关闭改条目时独占，页面读时共享，都是一会儿的事
//   - 拿着 mu 时只会再去拿 StateMachine.mu（取时钟与接上的几个函数，马上放开）与处理方 NoteTransition 里自己的内存锁；
//     反过来，拿着那两把时不来拿 mu
//   - 一个协程不同时拿两个集群的 mu：跨集群的检查逐个集群来
//
// 变化怎么交：改条目时发出的变化按先后排进 outbox，出锁之后由 deliver 一条一条交给处理方（落库、归组、发给订阅者）。
// 同一个集群同一时刻只有一个协程在交，所以先后就是发生的先后。outbox 里最多是这个集群一轮评估加一次检查产生的变化：
// 评估的协程交完才走，下一轮才会再产生
type clusterEntries struct {
	mu      sync.RWMutex
	entries map[string]*aiops.StateMachineEntry // 主体键 → 条目

	outbox []emission
	// delivering 有协程正在交；idle 它交完（outbox 空了）时关闭
	delivering bool
	idle       chan struct{}
}

// emission 一条已经发生、还没交给处理方的变化
type emission struct {
	ctx        context.Context
	transition aiops.IncidentTransition
	risk       *aiops.SubjectRisk
}

// clusterOf 一个集群的条目（没有就建；集群不多，建了不删）
func (sm *StateMachine) clusterOf(clusterID string) *clusterEntries {
	sm.mu.RLock()
	c := sm.clusters[clusterID]
	sm.mu.RUnlock()
	if c != nil {
		return c
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if c = sm.clusters[clusterID]; c == nil {
		c = &clusterEntries{entries: map[string]*aiops.StateMachineEntry{}}
		sm.clusters[clusterID] = c
	}
	return c
}

// noEntries 没评估过的集群：什么都没有
var noEntries = &clusterEntries{}

// peek 一个集群的条目，只读或只改已有条目时用；没评估过的集群给一份空的，不建
func (sm *StateMachine) peek(clusterID string) *clusterEntries {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	if c := sm.clusters[clusterID]; c != nil {
		return c
	}
	return noEntries
}

// allClusters 现在有哪些集群（一份副本，逐个去拿它们的锁）
func (sm *StateMachine) allClusters() map[string]*clusterEntries {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	out := make(map[string]*clusterEntries, len(sm.clusters))
	for id, c := range sm.clusters {
		out[id] = c
	}
	return out
}

// deliver 把这个集群排着的变化依次交给处理方，全部交完才返回（别的协程正在交时等它交完）。⛔ 不要拿着任何锁调
func (sm *StateMachine) deliver(c *clusterEntries) {
	c.mu.Lock()
	if c.delivering { // 正在交的那个协程会接着交完新排进来的
		idle := c.idle
		c.mu.Unlock()
		<-idle
		return
	}
	if len(c.outbox) == 0 {
		c.mu.Unlock()
		return
	}
	c.delivering, c.idle = true, make(chan struct{})
	c.mu.Unlock()

	handedOver := false
	defer func() {
		if !handedOver { // 处理方崩了：让出来，剩下的由下一次来交
			c.mu.Lock()
			c.stopDelivering()
			c.mu.Unlock()
		}
	}()
	for {
		c.mu.Lock()
		if len(c.outbox) == 0 {
			c.stopDelivering() // 与「看到空了」在同一次拿锁里：之后排进来的由排的人自己交
			c.mu.Unlock()
			handedOver = true
			return
		}
		next := c.outbox[0]
		c.outbox[0] = emission{}
		c.outbox = c.outbox[1:]
		c.mu.Unlock()
		sm.handler.OnTransition(next.ctx, next.transition, next.risk)
	}
}

// stopDelivering 拿着 mu 调
func (c *clusterEntries) stopDelivering() {
	c.delivering = false
	close(c.idle)
	if len(c.outbox) == 0 {
		c.outbox = nil
	}
}

// deliverEach 逐个集群检查之后交出去：各集群各用一个协程，一个写得慢时别的不等它。
// waitFor 为空串时等全部交完；否则只等这一个集群的，其余的在后台交（Wait 等它们）
func (sm *StateMachine) deliverEach(changed map[string]*clusterEntries, waitFor string) {
	var wg sync.WaitGroup
	for id, c := range changed {
		if id == waitFor {
			continue
		}
		wg.Add(1)
		sm.background.Add(1)
		go func() {
			defer sm.background.Done()
			defer wg.Done()
			sm.deliver(c)
		}()
	}
	if c := changed[waitFor]; c != nil {
		sm.deliver(c)
	}
	if waitFor == "" {
		wg.Wait()
	}
}

// Wait 等后台正在交的都交完（停机前调；须在不再有评估之后）
func (sm *StateMachine) Wait() { sm.background.Wait() }

// clock 状态机的时钟此刻的时刻
func (sm *StateMachine) clock() time.Time {
	sm.mu.RLock()
	now := sm.now
	sm.mu.RUnlock()
	return now()
}

// hooks 接上的两个函数（见 SetExpected）
func (sm *StateMachine) hooks() (expected func(string) (bool, bool), plan PlanLookup) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.expected, sm.plan
}

// sortedKeys 按键排好的次序。同一轮里开的几起按它走：事件号按先后给，源头并列时比的是事件号，先交出去的在合成的通知里排前面；
// 照映射的次序走，同一份输入每次归到的源头、代表的那一起都可能不同
func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
