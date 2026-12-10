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
	headline := BuildHeadline(BuildEvidence(records), len(risk.Members))
	if headline == nil {
		return nil
	}
	return &aiops.IncidentProblem{Signal: headline.Signal, Reason: headline.Reason}
}
