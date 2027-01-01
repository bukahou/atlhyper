package core

import (
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/statemachine"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 服务实体键带上环境（aiops.ServiceID）之后，换键之前开的、还没结束的事件怎么接着走。
//
// 换键之前事件的主体是不带环境的旧键。换键之后旧键不再有实体：不处理的话，旧键会被当成「对象已删除」进恢复观察，
// 新键从零开始、出问题时另开一起。这里做的：
//   - 带环境的服务实体、没有命名空间的服务实体（以前记成 default），它的旧键（aiops.ServiceID.LegacyKey）在状态机里
//     还有没结束的事件（警告、事件中、恢复观察）时，并到旧键这个主体上，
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
	OpenSubjects(clusterID string) []string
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
	var openByName map[[2]string][]string // （命名空间，服务名）→ 带环境、有没结束事件的主体；用到时才取
	for key := range entityRisks {
		id, ok := aiops.ParseServiceKey(key)
		if !ok {
			continue
		}
		if _, mapped := subjects[key]; mapped {
			continue
		}
		legacy := id.LegacyKey()
		if legacy == key || sm == nil || sm.OpenIncidentOf(clusterID, legacy) == "" {
			legacy = ""
		}
		if id.Env == "" && legacy == "" {
			// 反方向：这一轮认不出环境的服务实体（闲了很久、主控刚重启还没记下它的环境），这个服务名有一起带环境的事件没结束时并过去，
			// 免得那起事件被当成对象已删除；自己有没结束的事件、或有几起时不并
			if sm == nil || sm.OpenIncidentOf(clusterID, key) != "" {
				continue
			}
			if openByName == nil {
				openByName = openEnvSubjects(sm.OpenSubjects(clusterID))
			}
			if keys := openByName[[2]string{id.Namespace, id.Name}]; len(keys) == 1 {
				subjects[key] = keys[0]
			}
			continue
		}
		if legacy == "" {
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

// openEnvSubjects 带环境的服务主体按（命名空间，服务名）归
func openEnvSubjects(keys []string) map[[2]string][]string {
	out := map[[2]string][]string{}
	for _, k := range keys {
		if id, ok := aiops.ParseServiceKey(k); ok && id.Env != "" {
			out[[2]string{id.Namespace, id.Name}] = append(out[[2]string{id.Namespace, id.Name}], k)
		}
	}
	return out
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
