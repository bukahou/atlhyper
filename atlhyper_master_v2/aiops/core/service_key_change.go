package core

import (
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/baseline"
	"AtlHyper/atlhyper_master_v2/aiops/statemachine"
)

// 服务实体键带上环境（aiops.ServiceID）之后，换键之前开的、还没结束的事件怎么接着走。
//
// 换键之前事件的主体是不带环境的旧键。换键之后旧键不再有实体：不处理的话，旧键会被当成「对象已删除」进恢复观察，
// 新键从零开始、出问题时另开一起。这里做的：
//   - 带环境的服务实体，它的旧键在状态机里还有没结束的事件（警告、事件中、恢复观察）时，并到旧键这个主体上，
//     事件照旧在旧键上走（计时、复发、恢复都不变）；那起事件结束、条目清掉之后不再并，新键自己成主体
//   - 新键的基线从零学（前 aiops.ColdStartMinCount 个点只学不判）：学完之前并过去的主体不确认回落，
//     免得只因基线还判不了就把进行中的事件判成恢复；最多等 relearnHoldMax
//
// 只在内存里：主控重启后状态机从库里恢复旧键的条目，这里从重启那一刻起重新计 relearnHoldMax
type legacyServiceSubjects struct {
	mu        sync.Mutex
	firstSeen map[aiops.EntityRef]time.Time // （集群，旧键）→ 第一次并过去的时刻
}

// relearnHoldMax 并过去的主体因新键基线没学完而不确认回落，最多这么久（APM 服务约 30 秒一个新点，100 个点约 50 分钟）
const relearnHoldMax = 90 * time.Minute

// openIncidents 状态机里查主体有没有没结束的事件
type openIncidents interface {
	OpenIncidentOf(clusterID, subjectKey string) string
}

var _ openIncidents = (*statemachine.StateMachine)(nil)

// baselineStates 查实体的基线
type baselineStates interface {
	GetStates(clusterID, entityKey string) *aiops.EntityBaseline
}

var _ baselineStates = (*baseline.StateManager)(nil)

// alias 把这一轮带环境、旧键还有没结束事件的服务实体并到旧键的主体上（改 subjects），
// 返回新键基线还在学、要暂不确认回落的旧键主体
func (l *legacyServiceSubjects) alias(clusterID string, entityRisks map[string]*aiops.EntityRisk, subjects map[string]string,
	sm openIncidents, states baselineStates, now time.Time) map[string]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.firstSeen == nil {
		l.firstSeen = map[aiops.EntityRef]time.Time{}
	}
	seen := map[aiops.EntityRef]bool{}
	var relearning map[string]bool
	for key := range entityRisks {
		id, ok := aiops.ParseServiceKey(key)
		if !ok || id.Env == "" {
			continue
		}
		if _, mapped := subjects[key]; mapped {
			continue
		}
		legacy := id.LegacyKey()
		if sm == nil || sm.OpenIncidentOf(clusterID, legacy) == "" {
			continue
		}
		subjects[key] = legacy
		ref := aiops.EntityRef{ClusterID: clusterID, EntityKey: legacy}
		seen[ref] = true
		first, ok := l.firstSeen[ref]
		if !ok {
			first = now
			l.firstSeen[ref] = now
		}
		if now.Sub(first) < relearnHoldMax && stillLearning(states, clusterID, key) {
			if relearning == nil {
				relearning = map[string]bool{}
			}
			relearning[legacy] = true
		}
	}
	for ref := range l.firstSeen {
		if ref.ClusterID == clusterID && !seen[ref] {
			delete(l.firstSeen, ref)
		}
	}
	return relearning
}

// stillLearning 实体的基线还在冷启动：一个状态都没有，或有一项点数还不够
func stillLearning(states baselineStates, clusterID, entityKey string) bool {
	if states == nil {
		return false
	}
	b := states.GetStates(clusterID, entityKey)
	if b == nil || len(b.States) == 0 {
		return true
	}
	for _, st := range b.States {
		if st != nil && st.Count <= int64(aiops.ColdStartMinCount) {
			return true
		}
	}
	return false
}

// markRelearning 给新键基线还在学的旧键主体标上 Relearning（不确认回落）
func markRelearning(subjectRisks map[string]*aiops.SubjectRisk, relearning map[string]bool) {
	for key := range relearning {
		sr := subjectRisks[key]
		if sr == nil {
			continue
		}
		if sr.Evidence == nil {
			sr.Evidence = &aiops.SubjectEvidence{FreshRFinal: sr.RFinal}
		}
		sr.Evidence.Relearning = true
	}
}
