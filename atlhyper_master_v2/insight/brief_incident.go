package insight

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/model_v3/cluster"
)

const (
	// briefOthers 同时还有几起时，除了说的那一起最多再列几起
	briefOthers = 4
	// briefActiveScan 从还在进行的多少起里挑最要紧的
	briefActiveScan = 100
)

// incidentStory 出事时那一块要的几样
type incidentStory struct {
	detail     *aiops.IncidentDetail
	restarts   *memberRestarts
	lead       *model.BriefLead
	others     []model.IncidentRow
	othersMore int
}

// incidentStory 挑出最要紧的那一起，取它的详情、为什么、怎么办，与同时还在进行的另外几起。
// 返回的汇总里 ActiveLead 换成了挑出来的那一起；各样读不到时记下哪一部分，其余照出
func (b *Briefer) incidentStory(ctx context.Context, clusterID string, ov *model.IncidentsOverview, now time.Time, withInvestigation bool, failed func(string, error)) (*model.IncidentsOverview, incidentStory) {
	st := incidentStory{others: []model.IncidentRow{}}
	rows, _, err := b.src.GetAIOpsIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Phase: aiops.PhaseActive, Grouped: true,
		Expected: aiops.ExpectedExclude, Described: true, Limit: briefActiveScan})
	if err != nil {
		failed(model.BriefPartIncidents, err)
	}
	picked := *ov
	picked.ActiveLead = mostUrgent(ov.ActiveLead, rows)
	id := picked.ActiveLead.ID
	if st.detail, err = b.src.GetAIOpsIncidentDetail(ctx, id); err != nil {
		failed(model.BriefPartIncidentDetail, err)
		st.detail = nil
	}
	if st.detail != nil && hasPodMember(st.detail) {
		if pods, err := b.src.GetPods(ctx, clusterID, model.PodQueryOpts{}); err != nil {
			failed(model.BriefPartIncidentDetail, err)
		} else {
			st.restarts = recentMemberRestarts(st.detail, pods, now.Add(-RecentTerminationWindow))
		}
	}
	lead, others := splitLead(id, st.detail, rows)
	st.othersMore = max(0, len(others)-briefOthers)
	others = others[:len(others)-st.othersMore]
	ids := []string{id}
	for _, r := range others {
		ids = append(ids, r.ID)
	}
	causes, err := b.src.GetIncidentCauses(ctx, clusterID, ids)
	if err != nil {
		failed(model.BriefPartInvestigation, err)
	}
	causeOf := func(id string) *model.IncidentCause {
		if withInvestigation {
			return causes[id]
		}
		return causes[id].WithoutText()
	}
	for _, r := range others {
		st.others = append(st.others, model.IncidentRow{Incident: r, Cause: causeOf(r.ID)})
	}
	if lead == nil {
		return &picked, st
	}
	st.lead = &model.BriefLead{Incident: model.IncidentRow{Incident: lead, Cause: causeOf(id)}}
	if withInvestigation {
		inv, err := b.src.GetIncidentInvestigation(ctx, id, nil) // 只用结论，不用步骤
		if err != nil {
			failed(model.BriefPartInvestigation, err)
		} else {
			st.lead.Advice, st.lead.EarlierAt = adviceOf(inv), earlierRound(inv, st.detail)
		}
	}
	return &picked, st
}

// mostUrgent 说哪一起：默认是 first（开始最早的那一起或它的源头）；它正在好转、有别的还坏着的，或有更重的，换成那一起（同样重的取开始早的）
func mostUrgent(first *model.ActiveLead, rows []*aiops.Incident) *model.ActiveLead {
	weight := func(r *aiops.Incident) int {
		if r.Clearing != nil {
			return -1
		}
		return severity.Rank(r.Severity)
	}
	i := slices.IndexFunc(rows, func(r *aiops.Incident) bool { return r.ID == first.ID })
	if i < 0 {
		return first
	}
	best := rows[i]
	for _, r := range rows {
		if d := weight(r) - weight(best); d > 0 || d == 0 && best != rows[i] && r.StartedAt.Before(best.StartedAt) {
			best = r
		}
	}
	if best == rows[i] {
		return first
	}
	return &model.ActiveLead{ID: best.ID, SubjectType: best.SubjectType, SubjectName: best.SubjectName, Severity: best.Severity, Via: model.ActiveLeadViaSelf}
}

// splitLead 说的那一起（列表里没有时取详情里的那一份，都没有为 nil），与另外几起：更重的在前，正在好转的在后
func splitLead(id string, detail *aiops.IncidentDetail, rows []*aiops.Incident) (*aiops.Incident, []*aiops.Incident) {
	var lead *aiops.Incident
	others := []*aiops.Incident{}
	for _, r := range rows {
		if r.ID == id {
			lead = r
			continue
		}
		others = append(others, r)
	}
	if lead == nil && detail != nil {
		lead = &detail.Incident
	}
	slices.SortStableFunc(others, func(a, b *aiops.Incident) int {
		if (a.Clearing != nil) != (b.Clearing != nil) {
			if a.Clearing != nil {
				return 1
			}
			return -1
		}
		if d := severity.Rank(b.Severity) - severity.Rank(a.Severity); d != 0 {
			return d
		}
		return a.StartedAt.Compare(b.StartedAt)
	})
	return lead, others
}

// adviceOf 怎么办取第一条建议；只给了改代码的取那一条；没查完、没有建议为空串
func adviceOf(inv *model.IncidentInvestigation) string {
	if inv == nil || inv.Status != model.InvestigationDone {
		return ""
	}
	if len(inv.Proposals) > 0 {
		return inv.Proposals[0].Title
	}
	if len(inv.Findings.CodeFixes) > 0 {
		return inv.Findings.CodeFixes[0].Title
	}
	return ""
}

// earlierRound 结论早于这一轮的起点（复发后还没重新调查）时是那份结论的时刻，否则为 nil
func earlierRound(inv *model.IncidentInvestigation, detail *aiops.IncidentDetail) *string {
	if inv == nil || inv.Status != model.InvestigationDone || detail == nil {
		return nil
	}
	if at, err := time.Parse(time.RFC3339, inv.StartedAt); err != nil || !detail.BeforeRound(at) {
		return nil
	}
	return &inv.StartedAt
}

// incidentBrief 状态、徽章、色调与正文；「出了什么事」由 Lead 写，标题只在它读不到时用
func incidentBrief(out *model.OverviewBrief, ov *model.IncidentsOverview, detail *aiops.IncidentDetail, restarts *memberRestarts) {
	first := ov.ActiveLead
	out.State = model.BriefStateIncident
	out.Pill = model.BriefPillIncident
	out.IncidentID = &first.ID
	out.Tone = model.ToneWarn
	if severity.Rank(first.Severity) >= severity.Rank(severity.High) {
		out.Tone = model.ToneCrit
	}
	out.Title = model.NewPhrase(phrases.CodeBriefIncidentPlain, withSubject(map[string]any{}, first.SubjectType, first.SubjectName))
	out.Suggestions = plainPhrases(phrases.CodeAskHowToFix, phrases.CodeAskWhoElseAffected, phrases.CodeAskHappenedBefore)
	if detail == nil {
		return
	}
	since := detail.StartedAt.UTC().Format(time.RFC3339)
	out.Since = &since
	if detail.Clearing != nil {
		// 风险已回落、正在确认：不再说「正在出事」，正文写还要多久（秒数由后端给）
		out.Pill, out.Tone = model.BriefPillClearing, model.ToneWarn
		out.Body = append(out.Body, model.NewPhrase(phrases.CodeBriefIncidentClearing, map[string]any{"remainingSeconds": detail.Clearing.RemainingSeconds}))
	}
	if restarts != nil {
		out.Body = append(out.Body, model.NewPhrase(phrases.CodeBriefIncidentRestarts,
			map[string]any{"pods": restarts.pods, "count": restarts.restarts, "span": int(RecentTerminationWindow / time.Second)}))
	}
}

// memberRestarts 上一次重启在窗口内（或时刻不知道）的成员 Pod：几个、它们累计重启几次
type memberRestarts struct {
	pods, restarts int
}

func hasPodMember(detail *aiops.IncidentDetail) bool {
	for i := range detail.Members {
		if detail.Members[i].EntityType == "pod" {
			return true
		}
	}
	return false
}

// recentMemberRestarts 成员 Pod 里近期重启过的（与资源抽屉、节点结论同一条规则 recentRestartOf）；一个都没有为 nil
func recentMemberRestarts(detail *aiops.IncidentDetail, pods []cluster.Pod, cutoff time.Time) *memberRestarts {
	byKey := make(map[string]*cluster.Pod, len(pods))
	for i := range pods {
		byKey[aiops.EntityKey(pods[i].Summary.Namespace, "pod", pods[i].Summary.Name)] = &pods[i]
	}
	out := memberRestarts{}
	for i := range detail.Members {
		m := &detail.Members[i]
		pod, ok := byKey[m.EntityKey]
		if m.EntityType != "pod" || !ok {
			continue
		}
		if r, recent := recentRestartOf(pod, cutoff); recent {
			out.pods++
			out.restarts += int(r.restarts)
		}
	}
	if out.pods == 0 {
		return nil
	}
	return &out
}
