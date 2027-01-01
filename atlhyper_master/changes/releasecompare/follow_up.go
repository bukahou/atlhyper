package releasecompare

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// follow_up.go 变差了的好了没有

// statsStaleAfter 快照里的服务统计旧过这么久就不拿来看好了没有
const statsStaleAfter = 5 * time.Minute

// superseded 后面有一版看过了、和这一版不一样了（变差、没有变差、只在换版时变差过、好了）。还没看完的、没来得及看的、请求太少看不出的、
// 「发布前就在变差、之后没有更差」的都不算：这一版的变差还在，不因为又发了一版就不提了
func (r *followedRelease) superseded(id serviceresolve.TracedIdentity) bool {
	for n := r.next; n != nil; n = n.next {
		s := n.service(id)
		if !n.check.Judged || s == nil || s.Compare == nil {
			continue
		}
		switch s.Compare.Verdict.Status {
		case model.ReleaseVerdictWorse, model.ReleaseVerdictNormal, model.ReleaseVerdictBlip, model.ReleaseVerdictBetter:
			return true
		}
	}
	return false
}

// followUp 变差了的、发布前就在变差的，看好了没有：拿快照里最近一段（apm.SnapshotWindow）比发布那时平时的上沿，不查库。
// 好过一次就定下来；后面有一版和它不一样了的不再看（superseded）
func (r *followedRelease) followUp(snap *cluster.ClusterSnapshot, now time.Time) (changed bool) {
	for i := range r.check.Services {
		s := &r.check.Services[i]
		if s.Now != "" && !s.Superseded && r.superseded(serviceresolve.TracedIdentity{Namespace: s.Namespace, Name: s.Name, Env: s.Environment}) {
			s.Superseded, changed = true, true
		}
	}
	if snap.OTel == nil || now.Sub(r.at) > FollowFor {
		return changed
	}
	if at := snap.OTel.APMServicesAt; !at.IsZero() && (at.Add(-apm.SnapshotWindow).Before(r.at) || now.Sub(at) > statsStaleAfter) {
		return changed // 这一段里还有发布前的请求，或 Station 取不到新的、给的还是以前的
	}
	for i := range r.check.Services {
		s := &r.check.Services[i]
		if s.Compare == nil || s.Superseded || s.Now == model.ReleaseRecovered {
			continue
		}
		state := nowVersus(s.Compare.Verdict, snap, *s)
		if state == s.Now {
			continue
		}
		if s.Now, changed = state, true; state == model.ReleaseRecovered {
			s.RecoveredAt = now.Format(time.RFC3339)
		}
	}
	return changed
}

// nowVersus 变差了的（没有时是发布前就在变差的）那几项，现在还高不高过当时的上沿；请求不够数时说不出。都没有为空串
func nowVersus(v *model.ReleaseVerdict, snap *cluster.ClusterSnapshot, s model.CheckedService) string {
	if v == nil || v.Status != model.ReleaseVerdictWorse && v.Status != model.ReleaseVerdictAlready {
		return ""
	}
	var now model.ReleaseWindow
	fillWindow(&now, snap.OTel.APMServices, serviceresolve.TracedIdentity{Namespace: s.Namespace, Name: s.Name, Env: s.Environment})
	if state, judged := goneNow(v, &now, apm.SnapshotWindow); judged && (state == model.ReleaseStillWorse || onlyGone(v)) {
		return state
	}
	if now.Requests < int64(VerdictMinRequests) {
		return model.ReleaseUnclear
	}
	for _, judged := range v.Metrics {
		for _, m := range verdictMetrics {
			if counts(v, judged) && m.name == judged.Metric && m.value(&now) > judged.High {
				return model.ReleaseStillWorse
			}
		}
	}
	return model.ReleaseRecovered
}

// onlyGone 变差的只有请求几乎没了这一项
func onlyGone(v *model.ReleaseVerdict) bool {
	return !slices.ContainsFunc(v.Metrics, func(m model.ReleaseVerdictMetric) bool { return m.Worse && m.Metric != metricRequests })
}

// counts 这一项要不要说：变差了的只说变差的那几项，只在换版时变差过的说那几项，其余说发布前就在变差的
func counts(v *model.ReleaseVerdict, m model.ReleaseVerdictMetric) bool {
	switch v.Status {
	case model.ReleaseVerdictWorse:
		return m.Worse
	case model.ReleaseVerdictBlip:
		return m.Blip
	}
	return m.Already
}
