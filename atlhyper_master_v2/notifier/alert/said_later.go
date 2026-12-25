package alert

import "time"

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
	if f.MemoryKill != nil {
		kill := *f.MemoryKill
		kill.At = kill.At.In(now.Location())
		said.MemoryKill = &kill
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

// SayProblemOf 只说「严重度升高」的这一句换成前一次说的出了什么事，峰值风险按现在的
func (a *Alert) SayProblemOf(previous Alert) {
	now, before := a.SummaryFacts, previous.SummaryFacts
	if now == nil || now.Code != SummarySeverityRaised || before == nil || before.Code != SummaryEscalated {
		return
	}
	facts := *before
	if now.PeakRisk != nil {
		facts.PeakRisk = now.PeakRisk
	}
	a.Say(facts)
}
