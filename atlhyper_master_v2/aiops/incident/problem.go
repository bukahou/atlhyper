package incident

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// ProblemOf 这一轮主体风险说明的是什么问题：与事件页的主证据同一个判断（BuildEvidence + BuildHeadline，
// 原因类信号优先于工作负载不可用）。没有本地信号时为 nil
func ProblemOf(risk *aiops.SubjectRisk) *aiops.IncidentProblem {
	if risk == nil {
		return nil
	}
	var records []*database.AIOpsIncidentSignal
	for _, member := range risk.Members {
		if member == nil || member.RLocal == 0 {
			continue
		}
		for _, signal := range member.Signals {
			records = append(records, signalRecord("", member, signal, time.Time{}))
		}
	}
	evidence := BuildEvidence(records)
	headline := BuildHeadline(evidence, len(risk.Members))
	if headline == nil {
		return nil
	}
	problem := &aiops.IncidentProblem{Signal: headline.Signal, Reason: headline.Reason}
	for _, e := range evidence {
		if e.Signal == headline.Signal {
			problem.Usual, problem.Memory = e.Usual, e.Memory
			break
		}
	}
	if problem.Usual == nil && problem.Memory == nil {
		problem.Level = levelOf(risk, problem.Signal)
	}
	problem.OwnFault = signalWith(risk, func(s aiops.RiskSignal) *aiops.WorseThanUsual {
		if s.OwnFault && SignalOf(s.Metric) == problem.Signal {
			return s.Usual
		}
		return nil
	}) != nil
	switch problem.Signal {
	case aiops.SignalRolloutStuck:
		problem.Rollout = signalWith(risk, func(s aiops.RiskSignal) *aiops.StuckRollout { return s.Rollout })
	case aiops.SignalWorkloadUnavailable:
		problem.NoPods = signalWith(risk, func(s aiops.RiskSignal) *aiops.NoPods { return s.NoPods })
	}
	return problem
}

// levelOf 主体里属于这一类的信号现在的数：知道平时多少的优先，其余取分数最高的
func levelOf(risk *aiops.SubjectRisk, signal string) *aiops.SignalLevel {
	var best *aiops.SignalLevel
	var score float64
	for _, member := range risk.Members {
		if member == nil {
			continue
		}
		for _, s := range member.Signals {
			if s.Level == nil || SignalOf(s.Metric) != signal {
				continue
			}
			knows, known := s.Level.Usual != nil, best != nil && best.Usual != nil
			if best == nil || knows && !known || knows == known && s.Score > score {
				best, score = s.Level, s.Score
			}
		}
	}
	return best
}

// signalWith 主体的信号里第一条带着这份数的；都没有为 nil
func signalWith[T any](risk *aiops.SubjectRisk, pick func(aiops.RiskSignal) *T) *T {
	for _, member := range risk.Members {
		if member == nil {
			continue
		}
		for _, signal := range member.Signals {
			if found := pick(signal); found != nil {
				return found
			}
		}
	}
	return nil
}
