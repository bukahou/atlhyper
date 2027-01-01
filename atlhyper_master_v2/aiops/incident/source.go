package incident

import (
	"sort"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// Source 一起事件的源头：记下的根因实体；另有成员开始出问题（证据的首次时间）比它早时，以最早的那个为准。
//
// onset 是候选成员各自最早的证据时间（调用方只放能当源头的成员）。根因实体没有证据而别的成员有时，取最早的；
// 同样早时根因实体优先，其余按实体键排（结果稳定）。故障链、成员卡与 AI 上下文用同一个判断
func Source(rootCause string, onset map[string]time.Time) string {
	keys := make([]string, 0, len(onset))
	for k := range onset {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	source := rootCause
	at, ok := onset[rootCause]
	for _, k := range keys {
		if t := onset[k]; !ok || t.Before(at) {
			source, at, ok = k, t, true
		}
	}
	return source
}

// SignalOnsets 每个实体最早的证据时间；only 非空时只算其中的实体
func SignalOnsets(signals []*database.AIOpsIncidentSignal, only map[string]bool) map[string]time.Time {
	onset := map[string]time.Time{}
	for _, s := range signals {
		if s == nil || (only != nil && !only[s.EntityKey]) {
			continue
		}
		if t, has := onset[s.EntityKey]; !has || s.FirstSeen.Before(t) {
			onset[s.EntityKey] = s.FirstSeen
		}
	}
	return onset
}
