package pipeline

import (
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// MemoryFillingReader 一个工作负载「内存快到上限」现在的几个数；不在涨为 nil
type MemoryFillingReader interface {
	MemoryFillingNow(clusterID, subjectKey string) *aiops.MemoryFilling
}

// refreshMemory 「内存快到上限」隔一天再提醒时，用了多少、大约什么时候到上限换成现在的
func (p *AlertPipeline) refreshMemory(a *alert.Alert, now time.Time) {
	if p.repos.Memory == nil || a.SummaryFacts == nil || a.SummaryFacts.Problem == nil || a.SummaryFacts.Problem.Memory == nil {
		return
	}
	latest := p.repos.Memory.MemoryFillingNow(a.ClusterID, a.Labels[alert.LabelSubject])
	if latest == nil {
		return
	}
	facts, problem := *a.SummaryFacts, *a.SummaryFacts.Problem
	problem.Memory = latest
	facts.Problem, facts.At = &problem, now
	a.Say(facts)
}
