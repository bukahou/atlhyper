package core

import (
	"maps"
	"strings"
	"sync"
	"time"

	"AtlHyper/model_v3/cluster"
)

// one_cause_memory.go 判断一起坏的几处要记着的几样，只在内存里

// oneCauseMemory 判断要记着的：各集群从什么时候起一直看着、问过的答案、哪几起在等同伴
type oneCauseMemory struct {
	mu       sync.Mutex
	seen     map[string]lookSpan // 集群 → 从什么时候起一直有快照
	answers  map[string]oneCauseAnswer
	openedAt map[string]time.Time // 事件号 → 开立的时刻（刚开的那一会儿）
	waiting  map[string]time.Time // 事件号 → 等到什么时候看有没有同伴
	moved    map[string]time.Time // 集群与节点 → 从什么时候起不就绪、被封锁或标出压力
}

type lookSpan struct{ since, last time.Time }

type oneCauseAnswer struct {
	at         time.Time
	releasedAt time.Time
	often      bool
}

// look 记下这一刻有快照，返回从什么时候起一直看着
func (m *oneCauseMemory) look(clusterID string, now time.Time) time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen == nil {
		m.seen, m.answers, m.openedAt, m.waiting = map[string]lookSpan{}, map[string]oneCauseAnswer{}, map[string]time.Time{}, map[string]time.Time{}
	}
	s := m.seen[clusterID]
	if s.last.IsZero() || now.Sub(s.last) > lookGap {
		s.since = now
	}
	s.last = now
	m.seen[clusterID] = s
	maps.DeleteFunc(m.answers, func(_ string, a oneCauseAnswer) bool { return now.Sub(a.at) > answersKept })
	maps.DeleteFunc(m.openedAt, func(_ string, at time.Time) bool { return now.Sub(at) > time.Hour })
	maps.DeleteFunc(m.waiting, func(_ string, until time.Time) bool { return now.After(until) })
	return s.since
}

// noteNodes 记下各节点从什么时候起不就绪、被封锁或标出压力；一开始看就已经这样的不知道从什么时候起，记成很久以前
func (m *oneCauseMemory) noteNodes(clusterID string, nodes []cluster.Node, since, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.moved == nil {
		m.moved = map[string]time.Time{}
	}
	for i := range nodes {
		n := &nodes[i]
		key := clusterID + "\x00" + n.Summary.Name
		off := n.Summary.Ready != "True" || n.Spec.Unschedulable
		for _, c := range n.Conditions {
			off = off || c.Type != "Ready" && c.Status == "True"
		}
		at, had := m.moved[key]
		switch {
		case !off:
			delete(m.moved, key)
		case !had && now.Equal(since):
			m.moved[key] = time.Unix(0, 0)
		case !had:
			m.moved[key] = now
		default:
			m.moved[key] = at
		}
	}
}

// nodeMoved [from, to] 里有没有节点开始这样
func (m *oneCauseMemory) nodeMoved(clusterID string, from, to time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, at := range m.moved {
		if strings.HasPrefix(key, clusterID+"\x00") && !at.Before(from) && !at.After(to) {
			return true
		}
	}
	return false
}

// opened 一起事件刚开立
func (m *oneCauseMemory) opened(incidentID string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.openedAt == nil {
		m.openedAt = map[string]time.Time{}
	}
	m.openedAt[incidentID] = at
}

// holdOf 还没归组的这一起，自动调查先等到什么时候；不用等为零
func (m *oneCauseMemory) holdOf(incidentID string) time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	if until := m.waiting[incidentID]; !until.IsZero() {
		return until
	}
	if at := m.openedAt[incidentID]; !at.IsZero() {
		return at.Add(openedSettles)
	}
	return time.Time{}
}

// wait 记下这几起在等同伴
func (m *oneCauseMemory) wait(company map[string]time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.Copy(m.waiting, company)
}
