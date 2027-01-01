package actions

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// 方案执行前要齐的几项（model.PlanNeed*）。哪几项对哪种方案适用、怎么核对只在这里定，自动执行与人批准、详情都走 gapsOf：
//   - 目标数据是新的：会改集群的方案（抓剖析不改）。与观察同一套「这一轮真采到了」（judgeable），另要整份快照有取的时刻；
//     调副本还要 HPA 一类这一轮采到了（判不了归不归 HPA 管）；
//   - 快照带序号：会改集群的方案。不带序号的旧版 Agent 晚到的旧快照会被收下、盖掉新的（主控排不出先后）；
//   - 改的对象带 UID：会改集群的方案，对象在快照里而不带 UID（旧版 Agent）时缺：是不是同一个对象只能按创建时间核对（identity.go）；
//   - 认得准对象归不归 Argo CD 管：会改清单的方案（takeoverArgoUnknown）；
//   - 同一对象上一次的执行结果已核实：会改集群的方案（待核实见 verify.go）；
//   - 事件仍需处理：挂在事件上的方案。事件已关闭、进了恢复观察（风险已回落）都算不需处理（与事件页同一个 RecoveryOf）；
//   - 动作有依据、报告仍是最新：调查给的方案。报告是结构化的、有证实了的判断、把握不低于 model.PlanAutoMinConfidence；
//     同一起事件没有更新的深度分析（后台摘要不算）；
//   - 这条改动指得到依据：调查给的、会改集群的方案（change_evidence.go）；
//   - 授权仍有效：只对自动执行，执行那一刻重读档位与白名单（autoHeld 里核对）。
// 读不到、读库出错的那一项记成核对不了（Unverified），按缺算；人批准照常放行，只标出、记下。

// ReportSource 方案来源的调查报告（database.AIReportRepository 满足）
type ReportSource interface {
	ReportLister
	// GetByID 一份报告；没有时 (nil, nil)
	GetByID(ctx context.Context, id int64) (*database.AIReport, error)
}

// gapsOf 这个方案现在缺哪几项（不含授权，那一项只对自动执行）；snap / snapErr 是调用方已读到的这个集群的快照（抓剖析不用）
func (s *PlanService) gapsOf(ctx context.Context, p *model.ActionPlan, snap *cluster.ClusterSnapshot, snapErr error) []model.PlanNeedGap {
	gaps := []model.PlanNeedGap{}
	add := func(need string, unverified bool) {
		gaps = append(gaps, model.PlanNeedGap{Need: need, Unverified: unverified})
	}
	if !p.Change.IsReadOnly() {
		switch {
		case snapErr != nil:
			add(model.PlanNeedFreshData, true)
		case !freshForChange(snap, s.now(), p.Change):
			add(model.PlanNeedFreshData, false)
		}
		if snapErr == nil && snap != nil && snap.AgentRunID == "" {
			add(model.PlanNeedSequencedAgent, false)
		}
		if snapErr == nil && targetWithoutUID(snap, p.Change.Target) {
			add(model.PlanNeedTargetUID, false)
		}
		if snapErr == nil && takeoverOf(snap, p.Change) == takeoverArgoUnknown {
			add(model.PlanNeedOwnerKnown, false)
		}
		if previous, err := s.unverifiedOn(ctx, p); err != nil {
			log.Warn("核对同一对象上一次核实了没有失败", "plan", p.ID, "err", err)
			add(model.PlanNeedPreviousVerified, true)
		} else if len(previous) > 0 {
			add(model.PlanNeedPreviousVerified, false)
		}
	}
	if p.IncidentID != "" {
		inc, err := s.incidents.GetByID(ctx, p.IncidentID)
		switch {
		case err != nil:
			log.Warn("核对方案挂的事件失败", "plan", p.ID, "incident", p.IncidentID, "err", err)
			add(model.PlanNeedIncidentOpen, true)
		case !incidentNeedsHandling(inc):
			add(model.PlanNeedIncidentOpen, false)
		}
	}
	if p.Source == model.PlanSourceInvestigation {
		gaps = append(gaps, s.reportGaps(ctx, p)...)
		// 整份报告都没依据、或读不到报告时只说那一项
		reportFell := slices.ContainsFunc(gaps, func(g model.PlanNeedGap) bool { return g.Need == model.PlanNeedEvidence })
		if !p.Change.IsReadOnly() && !reportFell && len(p.Evidence) == 0 {
			add(model.PlanNeedChangeEvidence, p.Evidence == nil)
		}
	}
	return gaps
}

// freshForChange 这份快照能不能当成「目标数据是新的」：观察用的那一套（读得到、不太旧、对象那一类这一轮采到了），
// 另要有取的时刻（没有时说不上新旧）；调副本还要 HPA 一类这一轮采到了
func freshForChange(snap *cluster.ClusterSnapshot, now time.Time, c model.PlanChange) bool {
	if !judgeable(snap, now, c.Target) || snap.FetchedAt.IsZero() {
		return false
	}
	return c.Kind != model.ChangeScale || snap.HPAsCollected()
}

// incidentNeedsHandling 事件还要处理：在、没关、没进恢复观察（与事件页同一个恢复判断）
func incidentNeedsHandling(inc *database.AIOpsIncident) bool {
	if inc == nil {
		return false
	}
	r := aiops.RecoveryOf(aiops.EntityState(inc.State), inc.ResolvedAt != nil, inc.CloseReason, inc.StartedAt, inc.DurationS)
	return !r.Closed && !r.Recovered
}

// reportGaps 调查给的方案：给出建议的报告有没有依据、是不是那起事件最新的深度分析
func (s *PlanService) reportGaps(ctx context.Context, p *model.ActionPlan) []model.PlanNeedGap {
	unverified := []model.PlanNeedGap{{Need: model.PlanNeedEvidence, Unverified: true}, {Need: model.PlanNeedLatestReport, Unverified: true}}
	if s.routing.Reports == nil {
		return unverified
	}
	rep, err := s.routing.Reports.GetByID(ctx, p.ReportID)
	if err != nil {
		log.Warn("读方案来源的调查报告失败", "plan", p.ID, "report", p.ReportID, "err", err)
		return unverified
	}
	if rep == nil {
		return unverified // 报告已过保留期：说不上依据，也说不上有没有被取代
	}
	var gaps []model.PlanNeedGap
	if !reportEvidenced(rep) {
		gaps = append(gaps, model.PlanNeedGap{Need: model.PlanNeedEvidence})
	}
	all, err := s.routing.Reports.ListByIncident(ctx, rep.IncidentID)
	if err != nil {
		log.Warn("读事件的调查报告失败", "plan", p.ID, "incident", rep.IncidentID, "err", err)
		return append(gaps, model.PlanNeedGap{Need: model.PlanNeedLatestReport, Unverified: true})
	}
	for _, r := range all {
		if r.Role == aiops.InvestigationRoleAnalysis && r.Outdated == "" && r.NewerThan(rep) {
			return append(gaps, model.PlanNeedGap{Need: model.PlanNeedLatestReport})
		}
	}
	return gaps
}

// reportEvidenced 报告是结构化的、有证实了的判断、对根因的把握不低于门槛（只看结构化字段）
func reportEvidenced(rep *database.AIReport) bool {
	if rep.Findings == "" {
		return false // 旧的文字报告：没有结构化的把握与依据
	}
	var f model.InvestigationFindings
	if err := json.Unmarshal([]byte(rep.Findings), &f); err != nil {
		return false
	}
	return f.WellFounded()
}

// authorizedGap 自动执行那一刻：档位仍是「自己动手」、白名单仍含这一类；读不到档位时核对不了
func (s *PlanService) authorizedGap(ctx context.Context, c model.PlanChange) []model.PlanNeedGap {
	policy, err := s.policy.PlanPolicy(ctx)
	if err != nil {
		log.Warn("自动执行前读档位失败", "err", err)
		return []model.PlanNeedGap{{Need: model.PlanNeedAuthorized, Unverified: true}}
	}
	if !policy.AutoApproves(c) {
		return []model.PlanNeedGap{{Need: model.PlanNeedAuthorized}}
	}
	return nil
}

// autoHeldError 自动执行要的几项没齐：没有执行，方案留在待批准
type autoHeldError struct{ gaps []model.PlanNeedGap }

func (e *autoHeldError) Error() string { return model.ErrPlanAutoHeld.Error() }
func (e *autoHeldError) Unwrap() error { return model.ErrPlanAutoHeld }

// heldGaps 没自动执行时缺的几项；不是这种情况为 nil
func heldGaps(err error) []model.PlanNeedGap {
	var held *autoHeldError
	if errors.As(err, &held) {
		return held.gaps
	}
	return nil
}

// gapsJSON 缺的几项存进库（"[]" = 都齐）
func gapsJSON(gaps []model.PlanNeedGap) string {
	if gaps == nil {
		gaps = []model.PlanNeedGap{}
	}
	b, err := json.Marshal(gaps)
	if err != nil {
		return "" // 只有字符串与布尔，编码不会出错；真出错时记成「没记」，不记成都齐
	}
	return string(b)
}

// parseGaps 库里存的缺项；空串（没记）为 nil
func parseGaps(s string) ([]model.PlanNeedGap, error) {
	if s == "" {
		return nil, nil
	}
	gaps := []model.PlanNeedGap{}
	if err := json.Unmarshal([]byte(s), &gaps); err != nil {
		return nil, err
	}
	return gaps, nil
}
