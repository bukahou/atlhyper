package incident

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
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
	if problem.Signal == aiops.SignalRolloutStuck {
		problem.Rollout = rolloutOf(risk)
	}
	return problem
}

// rolloutOf 主体的信号里卡住的那次发布
func rolloutOf(risk *aiops.SubjectRisk) *aiops.StuckRollout {
	for _, member := range risk.Members {
		if member == nil {
			continue
		}
		for _, signal := range member.Signals {
			if signal.Rollout != nil {
				return signal.Rollout
			}
		}
	}
	return nil
}
