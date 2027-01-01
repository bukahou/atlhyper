// 调查跑着的时候事件恢复了：那份报告标明、没据此给方案（report_currency.go）。同一轮里又出问题时，它又对得上了
// （同一个毛病反复），而复发限次与「沿用上一份结论」都不会再查一遍 ⇒ 去掉标记，按它补建方案。
// 依据是恢复之前查的，补建的一律等人批准，⛔ 不自己执行
package investigation

import (
	"context"
	"encoding/json"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// restoreWithheldAdvice 这起事件最近一份深度分析是因恢复而没给方案的、事件又在出问题且还是同一轮：补建方案。
// 又开始了新的一轮的不动：那是上一轮的结论
func (e *Enricher) restoreWithheldAdvice(ctx context.Context, incidentID string) {
	if e.sources.ReportRepo == nil {
		return
	}
	reports, err := e.sources.ReportRepo.ListByIncident(ctx, incidentID)
	if err != nil {
		log.Warn("读调查报告失败，因恢复没给的方案这次不补", "incident", incidentID, "err", err)
		return
	}
	rep := database.LatestReport(reports, aiops.InvestigationRoleAnalysis, nil)
	if rep == nil || rep.Outdated != model.ReportOutdatedRecovered {
		return
	}
	inc, err := e.sources.IncidentRepo.GetByID(ctx, incidentID)
	if err != nil || inc == nil {
		log.Warn("读事件失败，因恢复没给的方案这次不补", "incident", incidentID, "err", err)
		return
	}
	timeline, err := e.sources.IncidentRepo.GetTimeline(ctx, incidentID)
	if err != nil {
		log.Warn("读事件的时间线失败，因恢复没给的方案这次不补", "incident", incidentID, "err", err)
		return
	}
	if casefile.Recovered(inc) || casefile.FromEarlierRound(rep.AsOf(), casefile.RoundStart(inc, timeline)) {
		return
	}
	// 先去掉标记（只有一次能去掉）再建：重启后再看一次时不会建两份
	if cleared, err := e.sources.ReportRepo.ClearOutdated(ctx, rep.ID, model.ReportOutdatedRecovered); err != nil || !cleared {
		if err != nil {
			log.Warn("去掉报告的恢复标记失败，因恢复没给的方案这次不补", "incident", incidentID, "report", rep.ID, "err", err)
		}
		return
	}
	log.Info("同一轮里又出问题，恢复前查的那份结论又对得上了，按它补建方案", "incident", incidentID, "report", rep.ID)
	if e.plans == nil || rep.Proposals == "" {
		return
	}
	var proposals []model.InvestigationProposal
	if err := json.Unmarshal([]byte(rep.Proposals), &proposals); err != nil {
		log.Error("报告的建议读不出，没有补建方案", "incident", incidentID, "report", rep.ID, "err", err)
		return
	}
	if err := e.plans.SupersedeProposals(ctx, inc.ClusterID, incidentID, rep.ID); err != nil {
		log.Warn("作废更早报告的待批准方案失败", "incident", incidentID, "err", err)
	}
	if err := e.plans.ProposeForApproval(ctx, inc.ClusterID, incidentID, rep.ID, proposals); err != nil {
		log.Warn("补建方案失败", "incident", incidentID, "report", rep.ID, "err", err)
	}
}

// restoreWithheldOnStart 启动时把还在出问题的事件各看一次：又出问题那一刻的处理在内存的队列里，重启就没了
func (e *Enricher) restoreWithheldOnStart(ctx context.Context) {
	open, err := e.sources.IncidentRepo.List(ctx, database.AIOpsIncidentQueryOpts{Open: true})
	if err != nil {
		log.Warn("读没关闭的事件失败，因恢复没给的方案启动时不补", "err", err)
		return
	}
	for _, inc := range open {
		if inc.Recurrence > 0 && !casefile.Recovered(inc) && !inc.IsExpected() {
			e.restoreWithheldAdvice(ctx, inc.ID)
		}
	}
}
