package impact

import (
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// LastSeenEvery 同一个被连带对象没有更大的失败次数 / 错误率时，「最近」多久写一次库（每轮都写会让库每 10 秒一行一写）
const LastSeenEvery = time.Minute

// Check 一起事件这一轮取到了某一类证据
type Check struct {
	IncidentID string
	Source     string
	At         time.Time
}

// Result 一轮要落库与要发出的
type Result struct {
	Impacts []*database.AIOpsIncidentImpact
	Checks  []Check
	// Changed 被连带对象多了的事件（带这起事件进行期间记下的全部，排序）
	Changed []aiops.IncidentAffectedUpdate
	// Grown 被连带对象比上一轮多了的事件号：只算这个进程里已经算过一轮的事件（刚开立、刚复发、主控刚启动那一轮记下的是当时就有的，不算多了）
	Grown []string
}

// Tracker 各集群在算的事件：每起已写过的行与取到过的证据类别，用来少写库、只在多了对象时发出。
// 这一轮不在组里的事件（恢复观察、关闭、归到了别人下面）从这里去掉，之后不再更新；复发后重新开始，库里同一行接着取大
type Tracker struct {
	mu       sync.Mutex
	clusters map[string]map[string]*incidentState
}

type incidentState struct {
	rows    map[string]*database.AIOpsIncidentImpact // 实体键 → 最近一次写进库的
	checked map[string]bool
}

// NewTracker 创建
func NewTracker() *Tracker {
	return &Tracker{clusters: map[string]map[string]*incidentState{}}
}

// Observe 一轮：groups 是这一轮在算的事件，checked 是这一轮取到了的证据类别，findings 是这一轮被连带的对象。
// 每起第一次算时另记一条 aiops.ImpactRoundEvaluated（算过；哪一类都没取到时据此写「没取到」而不是「没算过」）
func (t *Tracker) Observe(clusterID string, groups []string, checked []string, findings []Finding, now time.Time) Result {
	t.mu.Lock()
	defer t.mu.Unlock()
	previous := t.clusters[clusterID]
	current := make(map[string]*incidentState, len(groups))
	var res Result
	seenBefore := make(map[string]bool, len(groups))
	for _, id := range groups {
		st := previous[id]
		seenBefore[id] = st != nil
		if st == nil {
			st = &incidentState{rows: map[string]*database.AIOpsIncidentImpact{}, checked: map[string]bool{}}
		}
		current[id] = st
		for _, source := range append([]string{aiops.ImpactRoundEvaluated}, checked...) {
			if !st.checked[source] {
				st.checked[source] = true
				res.Checks = append(res.Checks, Check{IncidentID: id, Source: source, At: now})
			}
		}
	}
	grew := map[string]bool{}
	for _, f := range findings {
		st := current[f.IncidentID]
		if st == nil {
			continue
		}
		row := &database.AIOpsIncidentImpact{
			IncidentID: f.IncidentID, ClusterID: clusterID, EntityKey: f.EntityKey, Kind: f.Kind, Via: f.Via, Edge: f.Edge,
			Source: f.Source, FirstSeen: now, LastSeen: now, FailedCalls: f.Failed, PeakErrorPct: f.ErrorPct,
		}
		old := st.rows[f.EntityKey]
		if old == nil && len(st.rows) >= aiops.IncidentImpactsMax {
			// 到了上限：新对象不记（已有的照常更新），记一笔「有没记上的」（库里也按同一个上限再判一次，重启后内存从零数起）
			if !st.checked[aiops.ImpactRoundCapped] {
				st.checked[aiops.ImpactRoundCapped] = true
				res.Checks = append(res.Checks, Check{IncidentID: f.IncidentID, Source: aiops.ImpactRoundCapped, At: now})
			}
			continue
		}
		if old == nil {
			grew[f.IncidentID] = true
		} else if !needsWrite(old, row, now) {
			continue
		} else {
			row = merged(old, row)
		}
		st.rows[f.EntityKey] = row
		saved := *row
		res.Impacts = append(res.Impacts, &saved)
	}
	t.clusters[clusterID] = current
	for _, id := range groups {
		if !grew[id] {
			continue
		}
		keys := make([]string, 0, len(current[id].rows))
		for key := range current[id].rows {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		res.Changed = append(res.Changed, aiops.IncidentAffectedUpdate{ClusterID: clusterID, IncidentID: id, EntityKeys: keys})
		if seenBefore[id] {
			res.Grown = append(res.Grown, id)
		}
	}
	return res
}

// needsWrite 失败次数或错误率比库里的大，或「最近」该往后挪了
func needsWrite(old, row *database.AIOpsIncidentImpact, now time.Time) bool {
	return row.FailedCalls > old.FailedCalls || higher(row.PeakErrorPct, old.PeakErrorPct) || now.Sub(old.LastSeen) >= LastSeenEvery
}

// merged 写进库后的样子（与 UpsertImpact 的取大一致）：首次与经哪条路不变
func merged(old, row *database.AIOpsIncidentImpact) *database.AIOpsIncidentImpact {
	out := *old
	out.LastSeen = row.LastSeen
	out.FailedCalls = max(old.FailedCalls, row.FailedCalls)
	if higher(row.PeakErrorPct, old.PeakErrorPct) {
		out.PeakErrorPct = row.PeakErrorPct
	}
	return &out
}

func higher(v, than *float64) bool {
	return v != nil && (than == nil || *v > *than)
}
