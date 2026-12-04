package chain

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
)

// SourceDetail 按源头的判断（incident.Source：记下的根因实体；另有画成一环的成员开始出问题更早时取最早的）
// 换好根因实体的详情副本，以及源头与记下的根因实体是否不一致。不改传进来的详情
func SourceDetail(detail *aiops.IncidentDetail, signals []aiops.MemberSignal) (*aiops.IncidentDetail, bool) {
	drawn := map[string]bool{}
	for _, m := range detail.Members {
		if _, ok := typeRank[m.EntityType]; ok {
			drawn[m.EntityKey] = true
		}
	}
	onset := map[string]time.Time{}
	for _, s := range signals {
		if !drawn[s.EntityKey] {
			continue
		}
		if t, has := onset[s.EntityKey]; !has || s.FirstSeen.Before(t) {
			onset[s.EntityKey] = s.FirstSeen
		}
	}
	source := incident.Source(detail.RootCause, onset)
	if source == detail.RootCause {
		return detail, false
	}
	cp := *detail
	cp.RootCause = source
	return &cp, true
}
