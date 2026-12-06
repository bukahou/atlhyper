package insight

import (
	"context"
	"errors"
	"slices"
	"time"

	"AtlHyper/common/logger"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/model"
)

// BriefSource 总览简报的数据（service.Query 满足）：除了调查结论，都是总览同样权限能看到的
type BriefSource interface {
	GetIncidentsOverview(ctx context.Context, clusterID string, loc *time.Location, now time.Time) (*model.IncidentsOverview, error)
	GetAIOpsIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error)
	GetAIOpsClusterRisk(ctx context.Context, clusterID string) (*aiops.ClusterRisk, error)
	GetOverviewSignals(ctx context.Context, clusterID string) (*model.OverviewSignals, error)
	GetIncidentInvestigation(ctx context.Context, incidentID string, allow func(permission string) bool) (*model.IncidentInvestigation, error)
	// GetSLOSummary 各入口按目标窗口达标与否的汇总（与 SLO 页顶上的四个数同一份）
	GetSLOSummary(ctx context.Context, clusterID string) (*model.SLOSummary, error)
}

// BriefBuilder 生成总览简报（网关只认它）。withInvestigation：调用人有 ai.analyze，有事件时多一句调查定的根因
type BriefBuilder interface {
	Brief(ctx context.Context, clusterID string, now time.Time, withInvestigation bool) (*model.OverviewBrief, error)
}

var briefLog = logger.Module("Brief")

// Briefer 总览简报：按规则生成（不调大模型）
type Briefer struct {
	src BriefSource
}

// NewBriefer 创建简报生成器
func NewBriefer(src BriefSource) *Briefer { return &Briefer{src: src} }

// Brief 生成简报；集群还没上报快照时返回 ErrNotReady。各来源独立：读不到的那部分记进 Unavailable、原因记日志，其余照出
func (b *Briefer) Brief(ctx context.Context, clusterID string, now time.Time, withInvestigation bool) (*model.OverviewBrief, error) {
	var missing []string
	failed := func(part string, err error) {
		briefLog.Warn("简报读不到一部分，照出其余", "cluster", clusterID, "part", part, "err", err)
		missing = append(missing, part)
	}
	sig, err := b.src.GetOverviewSignals(ctx, clusterID)
	switch {
	case errors.Is(err, model.ErrSnapshotNotReady):
		return nil, ErrNotReady
	case err != nil || sig == nil:
		if err != nil {
			failed(model.BriefPartSignals, err)
		}
		sig = &model.OverviewSignals{}
	}
	ov, err := b.src.GetIncidentsOverview(ctx, clusterID, time.UTC, now)
	if err != nil {
		failed(model.BriefPartIncidents, err)
		ov = nil
	}
	risk, err := b.src.GetAIOpsClusterRisk(ctx, clusterID)
	if err != nil {
		failed(model.BriefPartRisk, err)
		risk = nil
	}
	sloSum, err := b.src.GetSLOSummary(ctx, clusterID)
	if err != nil {
		failed(model.BriefPartSLO, err)
		sloSum = nil
	}
	var detail *aiops.IncidentDetail
	var finding string
	if ov != nil && ov.Active > 0 && ov.ActiveFirst != nil {
		if detail, err = b.src.GetAIOpsIncidentDetail(ctx, ov.ActiveFirst.ID); err != nil {
			failed(model.BriefPartIncidentDetail, err)
			detail = nil
		}
		if withInvestigation {
			inv, err := b.src.GetIncidentInvestigation(ctx, ov.ActiveFirst.ID, nil) // 只用结论，不用步骤
			switch {
			case err != nil:
				failed(model.BriefPartInvestigation, err)
			case inv != nil && inv.Status == model.InvestigationDone && inv.Structured:
				finding = inv.Findings.RootCause.Statement
			}
		}
	}
	out := briefOf(ov, detail, risk, sig, sloSum, now)
	if finding != "" && out.State == model.BriefStateIncident {
		out.Body = append(out.Body, model.NewPhrase(CodeBriefIncidentInvestigation, map[string]any{"statement": finding}))
	}
	if ov == nil && slices.Contains(missing, model.BriefPartIncidents) {
		unknownBrief(out, sig)
	}
	if missing != nil {
		out.Unavailable = missing
	}
	return out, nil
}

// briefOf 规则本身（纯函数）。sloSum 为 nil = 入口达标情况没读到（不说入口那句）
func briefOf(ov *model.IncidentsOverview, detail *aiops.IncidentDetail, risk *aiops.ClusterRisk, sig *model.OverviewSignals, sloSum *model.SLOSummary, now time.Time) *model.OverviewBrief {
	grid := kpiGrid(sig, now)
	out := &model.OverviewBrief{GeneratedAt: now.UTC().Format(time.RFC3339), Basis: sig.Basis, Body: []model.Phrase{}, Minutes: make([]string, len(grid)), KPIs: briefKPIs(sig, risk, grid),
		Unavailable: []string{}}
	if out.Basis == nil {
		out.Basis = []string{}
	}
	for i, m := range grid {
		out.Minutes[i] = m.Format(time.RFC3339)
	}
	if n := len(grid); n > 0 {
		end := grid[n-1].Add(time.Minute) // 每格是一分钟的开始，最后一格算到它的末尾
		out.Window, out.ValueWindow = model.WindowBetween(grid[0], end), model.WindowBetween(grid[n-1], end)
	}
	if ov != nil && ov.Active > 0 && ov.ActiveFirst != nil {
		incidentBrief(out, ov, detail)
	} else {
		calmBrief(out, ov, risk, sig, sloSum)
	}
	return out
}

// unknownBrief 读不到事件汇总：不知道有没有事件，标题、徽章都不说「一切正常」（正文里其余读得到的照留）
func unknownBrief(out *model.OverviewBrief, sig *model.OverviewSignals) {
	out.State, out.Pill, out.Tone = model.BriefStateCalm, model.BriefPillUnknown, model.ToneWarn
	out.Title = model.NewPhrase(CodeBriefIncidentsUnknown, nil)
	out.Since = nil
	body := []model.Phrase{}
	for _, p := range out.Body {
		if p.Code != CodeBriefQuietWeek && p.Code != CodeBriefRecentIncidents {
			body = append(body, p)
		}
	}
	out.Body = body
}

func incidentBrief(out *model.OverviewBrief, ov *model.IncidentsOverview, detail *aiops.IncidentDetail) {
	first := ov.ActiveFirst
	out.State = model.BriefStateIncident
	out.Pill = model.BriefPillIncident
	out.IncidentID = &first.ID
	out.Tone = model.ToneWarn
	if severity.Rank(first.Severity) >= severity.Rank(severity.High) {
		out.Tone = model.ToneCrit
	}
	out.Title = model.NewPhrase(CodeBriefIncidentPlain, map[string]any{"subject": first.SubjectName})
	if detail != nil {
		since := detail.StartedAt.UTC().Format(time.RFC3339)
		out.Since = &since
		_, _, root := aiops.SplitEntityKey(detail.RootCause)
		switch {
		case detail.RootCause != "" && root != first.SubjectName:
			out.Title = model.NewPhrase(CodeBriefIncidentRoot, map[string]any{"subject": first.SubjectName, "root": root})
		case detail.Headline != nil:
			out.Title = model.NewPhrase(CodeBriefIncidentSignal, map[string]any{"subject": first.SubjectName, "signal": detail.Headline.Signal})
		}
		if h := detail.Headline; h != nil && h.TotalMembers > 1 {
			out.Body = append(out.Body, model.NewPhrase(CodeBriefIncidentMembers, map[string]any{"affected": h.AffectedMembers, "total": h.TotalMembers}))
		}
		if detail.Impact.RestartsTotal != nil && *detail.Impact.RestartsTotal > 0 {
			out.Body = append(out.Body, model.NewPhrase(CodeBriefIncidentRestarts, map[string]any{"count": *detail.Impact.RestartsTotal}))
		}
	}
	if ov.Active > 1 {
		out.Body = append(out.Body, model.NewPhrase(CodeBriefIncidentMore, map[string]any{"count": ov.Active - 1}))
	}
	out.Suggestions = phrases(CodeAskHowToFix, CodeAskWhoElseAffected, CodeAskHappenedBefore)
}

func calmBrief(out *model.OverviewBrief, ov *model.IncidentsOverview, risk *aiops.ClusterRisk, sig *model.OverviewSignals, sloSum *model.SLOSummary) {
	out.State = model.BriefStateCalm
	// 没有事件不等于一切正常：有异常信号（还没到开事件的程度）或有入口没达标时，标题、色调、徽章都不说「一切正常」。
	// 入口达不达标与 SLO 页同一份汇总：按各入口的目标窗口，只数判得出的（目标窗口里有请求）
	anomalies := risk != nil && risk.AnomalyCount > 0
	ingressDown := sloSum != nil && sloSum.Judged > 0 && sloSum.Passing < sloSum.Judged
	switch {
	case anomalies:
		out.Title = model.NewPhrase(CodeBriefCalmAnomalies, map[string]any{"count": risk.AnomalyCount})
	case ingressDown:
		out.Title = model.NewPhrase(CodeBriefCalmIngress, map[string]any{"count": sloSum.Judged - sloSum.Passing, "total": sloSum.Judged})
	case risk != nil && risk.TotalEntities > 0:
		out.Title = model.NewPhrase(CodeBriefCalm, map[string]any{"entities": risk.TotalEntities})
	default:
		out.Title = model.NewPhrase(CodeBriefCalmPlain, nil)
	}
	out.Tone, out.Pill = model.ToneOK, model.BriefPillAllClear
	if anomalies || ingressDown {
		out.Tone, out.Pill = model.ToneWarn, model.BriefPillWatch
	}
	if sloSum != nil && sloSum.Judged > 0 {
		out.Body = append(out.Body, model.NewPhrase(CodeBriefIngressStatus, map[string]any{"healthy": sloSum.Passing, "total": sloSum.Judged, ParamSpan: TargetSpanParam(sloSum.WindowDays)}))
	}
	if ov != nil {
		out.Since = ov.LastResolvedAt
		if ov.Last7d > 0 {
			out.Body = append(out.Body, model.NewPhrase(CodeBriefRecentIncidents, map[string]any{"count": ov.Last7d}))
		} else {
			out.Body = append(out.Body, model.NewPhrase(CodeBriefQuietWeek, nil))
		}
	}
	if sig.Tightest != nil {
		out.Body = append(out.Body, model.NewPhrase(CodeBriefTightestNode, map[string]any{"node": sig.Tightest.Name, "pct": sig.Tightest.MemPct}))
	}
	out.Suggestions = phrases(CodeAskLast24h, CodeAskTightestNode, CodeAskErrorBudget)
}

func phrases(codes ...string) []model.Phrase {
	out := make([]model.Phrase, len(codes))
	for i, c := range codes {
		out[i] = model.NewPhrase(c, nil)
	}
	return out
}
