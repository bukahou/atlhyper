package core

import (
	"context"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// memory_kill.go 容器内存撑满被终止：多半马上又起来了，事件到不了升级，也就没人知道，而它多半还会再来。
// 一个工作负载 24 小时里的第一次，开着事件（没升级）也告诉人一次

// memoryKillQuiet 告诉过之后这么久以内又来的不再单独告诉，按「反复出现」的规矩（近 24 小时满几次才发）
const memoryKillQuiet = 24 * time.Hour

// memoryKills 各工作负载上一次因为它告诉人是哪一次；主控启动之前的从库里已记下的信号认
type memoryKills struct {
	mu   sync.Mutex
	told map[string]*toldMemoryKill // 集群 / 主体键
	// from 主控什么时候启动的
	from time.Time
}

type toldMemoryKill struct {
	at       time.Time
	incident string
	// killed 被终止的容器（Pod/容器）→ 那一次的时刻；more 这一起里还有别的事告诉过人
	killed map[string]time.Time
	more   bool
}

// note 记下这次变化，填上要不要告诉人（First）、这一起里是不是已经告诉过（Told）
func (m *memoryKills) note(t aiops.IncidentTransition, kill *aiops.MemoryKill, killed map[string]time.Time, seenBefore func(until time.Time) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, one := range m.told {
		if t.At.Sub(one.at) >= memoryKillQuiet && one.incident != t.IncidentID {
			delete(m.told, k)
		}
	}
	key := t.ClusterID + "/" + t.SubjectKey
	one := m.told[key]
	switch {
	case one != nil && one.incident == t.IncidentID && !one.more:
		again := !kill.Back
		for name, at := range killed {
			before, seen := one.killed[name]
			again = again || seen && at.After(before)
			one.killed[name] = at
		}
		if t.ToState == aiops.StateIncident || t.Kind == aiops.TransitionSeverityRaised { // 没升级就升到「高」的也会告诉人
			kill.Told, one.more = !again, again
		}
	case one == nil && t.ToState == aiops.StateWarning && !(t.At.Sub(m.from) < memoryKillQuiet && seenBefore(m.from)):
		kill.First = true
		if m.told == nil {
			m.told = map[string]*toldMemoryKill{}
		}
		m.told[key] = &toldMemoryKill{at: t.At, incident: t.IncidentID, killed: killed}
	case one == nil && t.Kind == aiops.TransitionSeverityRaised && t.ToState == aiops.StateIncident: // 升高严重度的那一条里写的就是它
		m.remember(key, t, killed)
	}
}

func (m *memoryKills) remember(key string, t aiops.IncidentTransition, killed map[string]time.Time) {
	if m.told == nil {
		m.told = map[string]*toldMemoryKill{}
	}
	m.told[key] = &toldMemoryKill{at: t.At, incident: t.IncidentID, killed: killed, more: true}
}

// noteTold 记下这一次已经告诉过人（跟着「内存快到上限」那一起说的）：之后一天里又来的不再单独告诉
func (m *memoryKills) noteTold(t aiops.IncidentTransition, killed map[string]time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.remember(t.ClusterID+"/"+t.SubjectKey, t, killed)
}

// endOnlyTold 这一起里告诉过人的只有「被终止了、已经起来」那一条：这次恢复把它结束、不另发。只算一次，之后再出的照平常的规矩
func (m *memoryKills) endOnlyTold(t aiops.IncidentTransition) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	one := m.told[t.ClusterID+"/"+t.SubjectKey]
	if one == nil || one.incident != t.IncidentID || one.more {
		return false
	}
	one.more = true
	return true
}

// otherNews 这一起里又有别的事要告诉人
func (m *memoryKills) otherNews(t aiops.IncidentTransition) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if one := m.told[t.ClusterID+"/"+t.SubjectKey]; one != nil && one.incident == t.IncidentID && t.ToState == aiops.StateIncident {
		one.more = true
	}
}

// memoryKillOf 这次变化里容器内存撑满被终止的那一次；没有为 nil。落库之前调（要看库里以前记下的）
func (e *engine) memoryKillOf(ctx context.Context, t aiops.IncidentTransition, risk *aiops.SubjectRisk) *aiops.MemoryKill {
	if t.Expected != nil {
		return nil
	}
	switch t.Kind {
	case aiops.TransitionRecoveryStarted:
		if e.memoryKills.endOnlyTold(t) {
			return &aiops.MemoryKill{Told: true}
		}
		return nil
	case aiops.TransitionCreated, aiops.TransitionRecurred, aiops.TransitionSeverityRaised, aiops.TransitionEscalated:
	default:
		return nil
	}
	var kill *aiops.MemoryKill
	var killed map[string]time.Time
	if pods, only := memoryKilledPods(risk); len(pods) > 0 && e.store != nil {
		if snap, err := e.store.GetSnapshot(t.ClusterID); err == nil && snap != nil {
			kill, killed = latestMemoryKill(snap, pods)
		}
		if !only {
			e.memoryKills.otherNews(t) // 还有别的容器异常（反复崩等）：这一起不只是「被终止了一次」
		}
	}
	if kill == nil {
		e.memoryKills.otherNews(t)
		if kill = e.killedWhileFilling(t, risk); kill == nil {
			kill = e.loopingKill(t, risk)
		}
		return kill
	}
	e.memoryKills.note(t, kill, killed, func(until time.Time) bool { return e.memoryKilledBefore(ctx, t, until) })
	return kill
}

// loopingSince 这一轮坏起之前不久被终止的也算；loopingRecent 坏了很久的，只看最近这么久里被终止过没有
const (
	loopingSince  = 2 * time.Minute
	loopingRecent = 15 * time.Minute
)

// loopingKill 反复重启、没就绪的容器，最近一次结束是因为内存到了上限：说清为什么。不是为 nil
func (e *engine) loopingKill(t aiops.IncidentTransition, risk *aiops.SubjectRisk) *aiops.MemoryKill {
	if risk == nil || e.store == nil {
		return nil
	}
	pods := map[string]bool{}
	for _, m := range risk.Members {
		if m != nil && m.EntityType == "pod" && slices.ContainsFunc(m.Signals, func(s aiops.RiskSignal) bool { return s.Metric == containerAnomalyMetric }) {
			pods[m.EntityKey] = true
		}
	}
	if len(pods) == 0 {
		return nil
	}
	snap, err := e.store.GetSnapshot(t.ClusterID)
	if err != nil || snap == nil {
		return nil
	}
	kill, _ := latestMemoryKill(snap, pods)
	if kill == nil || kill.At.Before(t.EpisodeStartedAt.Add(-loopingSince)) || t.At.Sub(kill.At) > loopingRecent {
		return nil
	}
	kill.Looping = true
	return kill
}

// memoryKilledPods 主体的成员里因为内存撑满被终止的 Pod（实体键）；only = 没有别的容器异常
func memoryKilledPods(risk *aiops.SubjectRisk) (pods map[string]bool, only bool) {
	if risk == nil {
		return nil, false
	}
	pods, only = map[string]bool{}, true
	for _, member := range risk.Members {
		if member == nil {
			continue
		}
		for _, s := range member.Signals {
			switch {
			case s.Metric != containerAnomalyMetric:
			case s.Reason == aiops.ReasonOOMKilled:
				pods[member.EntityKey] = true
			default:
				only = false
			}
		}
	}
	return pods, only
}

// latestMemoryKill 这几个 Pod（实体键）里最近一次被终止的容器，与各容器被终止的时刻（Pod/容器）
func latestMemoryKill(snap *cluster.ClusterSnapshot, pods map[string]bool) (last *aiops.MemoryKill, killed map[string]time.Time) {
	killed = map[string]time.Time{}
	count, back := map[string]bool{}, true
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if !pods[aiops.EntityKey(p.Summary.Namespace, "pod", p.Summary.Name)] {
			continue
		}
		for j := range p.Containers {
			c := &p.Containers[j]
			if c.LastTerminationReason != aiops.ReasonOOMKilled && c.StateReason != aiops.ReasonOOMKilled {
				continue
			}
			at, _ := c.LastTerminatedAt()
			count[p.Summary.Name], killed[p.Summary.Name+"/"+c.Name] = true, at
			back = back && c.State == "running" && c.Ready
			if last == nil || at.After(last.At) {
				last = &aiops.MemoryKill{Pod: p.Summary.Name, Container: c.Name, Limit: c.Limits["memory"], At: at, Restarts: int(c.RestartCount)}
			}
		}
	}
	if last != nil {
		last.Pods, last.Back = len(count), back
	}
	return last, killed
}

// memoryKilledBefore 库里记着这个工作负载 24 小时内、主控启动之前已经因为内存撑满开过
func (e *engine) memoryKilledBefore(ctx context.Context, t aiops.IncidentTransition, until time.Time) bool {
	seen, err := e.incidentStore.SignalSeen(ctx, t.ClusterID, t.SubjectKey, containerAnomalyMetric, aiops.ReasonOOMKilled, t.At.Add(-memoryKillQuiet), until)
	if err != nil {
		log.Warn("查以前有没有因为内存撑满开过失败，按没有算", "cluster", t.ClusterID, "subject", t.SubjectKey, "err", err)
	}
	return seen
}
