package alertcond

import (
	"sync"
	"time"
)

// shownStates 各条条件的进度给别处看的样子：判完一轮整份换掉。判的过程中来问的，马上答上一轮的
type shownStates struct {
	mu   sync.RWMutex
	byID map[string]shownState
}

// shownState 一条条件的进度里别处要看的几样
type shownState struct {
	clusterID, subject, incidentID string
	clearSince, confirmAt          time.Time // 回到线内、正在等保持期时才有
}

func (v *shownStates) replace(states map[string]*condState) {
	byID := make(map[string]shownState, len(states))
	for id, st := range states {
		if st.phase == phaseIdle {
			continue
		}
		one := shownState{clusterID: st.clusterID, subject: st.subject, incidentID: st.incidentID}
		if st.phase == phaseFiring && !st.clearSince.IsZero() && st.exitHold > 0 {
			one.clearSince, one.confirmAt = st.clearSince, st.clearSince.Add(st.exitHold)
		}
		byID[id] = one
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.byID = byID
}

// incidentOf 这条条件开着（或并进）的那一起；没有时为空
func (v *shownStates) incidentOf(conditionID string) string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.byID[conditionID].incidentID
}

// clearingOf 见 Service.ClearingOf
func (v *shownStates) clearingOf(clusterID, subjectKey, incidentID string) (since, confirmAt time.Time, ok bool) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	for _, one := range v.byID {
		if one.incidentID == incidentID && one.clusterID == clusterID && one.subject == subjectKey && !one.clearSince.IsZero() {
			return one.clearSince, one.confirmAt, true
		}
	}
	return time.Time{}, time.Time{}, false
}
