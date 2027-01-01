package core

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// raised 不经风险评分、直接交给状态机的一份风险：送来之前已经连着确认过
type raised struct {
	risk float64
	// confirmed 其中不用再等保持期的那一份：高过开立的线就当场开，高过升级的线就当场升级
	confirmed float64
	since     time.Time
	// held 这一轮没有新证据、接着用上一次的
	held   bool
	signal aiops.RiskSignal
}

// raiseSubject 把一份风险接到对象的主体风险上（没有就建一个）：领头是对象自己，这一条是它的信号（接在对象原有的信号后面）。
// 没有标成接着用上一次的（held）才算这一轮的新证据、才不用再等保持期
func raiseSubject(subjectRisks map[string]*aiops.SubjectRisk, key string, r raised) *aiops.SubjectRisk {
	sr := subjectRisks[key]
	if sr == nil {
		sr = &aiops.SubjectRisk{SubjectKey: key}
		subjectRisks[key] = sr
	}
	before := sr.RFinal
	ns, kind, name := aiops.SplitEntityKey(key)
	own := &aiops.EntityRisk{EntityKey: key, EntityType: kind, Namespace: ns, Name: name, WTime: 1, FirstAnomaly: r.since.Unix()}
	others := make([]*aiops.EntityRisk, 0, len(sr.Members))
	for _, m := range sr.Members {
		if m.EntityKey == key {
			merged := *m
			own = &merged
			continue
		}
		others = append(others, m)
	}
	if own.FirstAnomaly == 0 || r.since.Unix() < own.FirstAnomaly {
		own.FirstAnomaly = r.since.Unix()
	}
	own.RLocal, own.RWeighted, own.RFinal = max(own.RLocal, r.risk), max(own.RWeighted, r.risk), max(own.RFinal, r.risk)
	own.RiskLevel = aiops.RiskLevel(own.RFinal)
	own.Signals = append(append([]aiops.RiskSignal(nil), own.Signals...), r.signal)
	sr.Members = append([]*aiops.EntityRisk{own}, others...)
	if sr.Lead == nil || sr.Lead.EntityKey == key || own.RFinal >= sr.Lead.RFinal {
		sr.Lead = own
	}
	sr.RFinal = max(sr.RFinal, own.RFinal)
	if r.held {
		if sr.Evidence == nil {
			sr.Evidence = &aiops.SubjectEvidence{FreshRFinal: before}
		}
		return sr
	}
	if sr.Evidence != nil {
		sr.Evidence.FreshRFinal = max(sr.Evidence.FreshRFinal, r.risk)
	}
	if c := sr.Confirmed; c == nil {
		sr.Confirmed = &aiops.ConfirmedRisk{RFinal: r.confirmed, Since: r.since}
	} else {
		c.RFinal = max(c.RFinal, r.confirmed)
		if r.since.Before(c.Since) {
			c.Since = r.since
		}
	}
	return sr
}
