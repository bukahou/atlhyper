package alert

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// said_later.go 隔了一阵子才说出去的那一句怎么写

// staleAfter 数隔了这么久才说出去，就写明是什么时候的。一条变化从发生到发出去，正常最多隔一个分组间隔（出厂 5 分钟）
const staleAfter = 10 * time.Minute

// AsOf 在 now 这一刻说出去的样子：里面写出来的时刻按 now 的时区；「已经多久」算到这一刻，里面的数是早先的、写明是什么时候的
// （已结束的不改这两样）
func (a Alert) AsOf(now time.Time) Alert {
	a.SummaryFacts = a.SummaryFacts.asOf(now, a.Status != StatusResolved)
	return a
}

func (f *SummaryFacts) asOf(now time.Time, ongoing bool) *SummaryFacts {
	if f == nil {
		return nil
	}
	said := *f
	said.Inner = f.Inner.asOf(now, ongoing)
	for _, at := range []*time.Time{&said.Since, &said.BlindFrom, &said.BlindTo} {
		if !at.IsZero() {
			*at = at.In(now.Location())
		}
	}
	if f.MemoryKill != nil {
		kill := *f.MemoryKill
		kill.At = kill.At.In(now.Location())
		said.MemoryKill = &kill
	}
	if f.Detector != nil && !f.Detector.NotAfter.IsZero() {
		detector := *f.Detector
		detector.NotAfter = detector.NotAfter.In(now.Location())
		said.Detector = &detector
	}
	if f.Detector != nil && f.Detector.Silent != nil {
		detector := *f.Detector
		detector.Silent = detector.Silent.In(now.Location())
		said.Detector = &detector
	}
	if f.Detector != nil && (f.Detector.Script != nil || f.Detector.Container != nil) {
		detector := *f.Detector
		detector.Script, detector.Container = detector.Script.In(now.Location()), detector.Container.In(now.Location())
		said.Detector = &detector
	}
	if f.Problem != nil && f.Problem.Memory != nil {
		problem, memory := *f.Problem, f.Problem.Memory.In(now.Location())
		problem.Memory, said.Problem = &memory, &problem
	}
	if ongoing && !f.At.IsZero() && now.Sub(f.At) >= staleAfter {
		said.At, said.numbersAt = now, f.At.In(now.Location())
	}
	return &said
}

// SinceTold 又变重的这一句，写上上一次告诉人时还剩几个副本；还没告诉过人的（归在源头下面时压着的），只说出了什么事，不说变重
func (a *Alert) SinceTold(previous Alert, told bool) {
	now, before := a.SummaryFacts, previous.SummaryFacts
	if now == nil || now.Code != SummarySeverityRaised || before == nil {
		return
	}
	facts := *now
	if !told {
		if facts.Code = before.Code; facts.Code != SummaryCondition && facts.Code != SummaryDetector {
			facts.Code = SummaryEscalated
		}
		if facts.Problem == nil {
			facts.Problem = before.Problem
		}
	} else if before.Serving != nil {
		facts.ServingWas = &before.Serving.Available
	}
	a.Say(facts)
}

// SayLasted 恢复的那一句写上一共坏了多久（按告警的开始与结束），与原来是什么问题
func (a *Alert) SayLasted() {
	if a.SummaryFacts == nil || a.EndsAt == nil || a.StartsAt.IsZero() {
		return
	}
	facts := *a.SummaryFacts
	facts.LastedSeconds = int64(a.EndsAt.Sub(a.StartsAt) / time.Second)
	if signal := a.Details[DetailProblemSignal]; signal != "" && facts.Code == SummaryRiskCleared {
		facts.Problem = &aiops.IncidentProblem{Signal: signal, Reason: a.Details[DetailProblemReason]}
	}
	a.Say(facts)
}
