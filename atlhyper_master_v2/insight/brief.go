package insight

import (
	"AtlHyper/common/logger"
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/model"
)

// BriefSource 总览简报的数据（service.Query 满足）：都是总览同样权限能看到的
type BriefSource interface {
	GetIncidentsOverview(ctx context.Context, clusterID string, loc *time.Location, now time.Time) (*model.IncidentsOverview, error)
	GetAIOpsIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error)
	GetAIOpsClusterRisk(ctx context.Context, clusterID string) (*aiops.ClusterRisk, error)
	GetOverviewSignals(ctx context.Context, clusterID string) (*model.OverviewSignals, error)
}

// BriefBuilder 生成总览简报（网关只认它）
type BriefBuilder interface {
	Brief(ctx context.Context, clusterID string, now time.Time) (*model.OverviewBrief, error)
}

var briefLog = logger.Module("Brief")

// Briefer 总览简报：按规则生成（不调大模型）
type Briefer struct {
	src BriefSource
}

// NewBriefer 创建简报生成器
func NewBriefer(src BriefSource) *Briefer { return &Briefer{src: src} }

// Brief 生成简报；集群还没上报快照时返回 ErrNotReady
func (b *Briefer) Brief(ctx context.Context, clusterID string, now time.Time) (*model.OverviewBrief, error) {
	sig, err := b.src.GetOverviewSignals(ctx, clusterID)
	if errors.Is(err, model.ErrSnapshotNotReady) {
		return nil, ErrNotReady
	}
	if err != nil {
		return nil, err
	}
	ov, err := b.src.GetIncidentsOverview(ctx, clusterID, time.UTC, now)
	if err != nil {
		return nil, err
	}
	// 有没有事件决定整份简报说什么，读不到就失败；风险与事件详情只是补充，读不到时少那一部分，简报照出
	risk, err := b.src.GetAIOpsClusterRisk(ctx, clusterID)
	if err != nil {
		briefLog.Warn("简报读集群风险失败，不带风险", "cluster", clusterID, "err", err)
		risk = nil
	}
	var detail *aiops.IncidentDetail
	if ov != nil && ov.Active > 0 && ov.ActiveFirst != nil {
		if detail, err = b.src.GetAIOpsIncidentDetail(ctx, ov.ActiveFirst.ID); err != nil {
			briefLog.Warn("简报读事件详情失败，不带详情", "incident", ov.ActiveFirst.ID, "err", err)
			detail = nil
		}
	}
	return briefOf(ov, detail, risk, sig, now), nil
}

// briefOf 规则本身（纯函数）
func briefOf(ov *model.IncidentsOverview, detail *aiops.IncidentDetail, risk *aiops.ClusterRisk, sig *model.OverviewSignals, now time.Time) *model.OverviewBrief {
	grid := kpiGrid(sig, now)
	out := &model.OverviewBrief{GeneratedAt: now.UTC().Format(time.RFC3339), Basis: sig.Basis, Body: []model.Phrase{}, Minutes: make([]string, len(grid)), KPIs: briefKPIs(sig, risk, grid)}
	for i, m := range grid {
		out.Minutes[i] = m.Format(time.RFC3339)
	}
	if ov != nil && ov.Active > 0 && ov.ActiveFirst != nil {
		incidentBrief(out, ov, detail)
	} else {
		calmBrief(out, ov, risk, sig)
	}
	return out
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

func calmBrief(out *model.OverviewBrief, ov *model.IncidentsOverview, risk *aiops.ClusterRisk, sig *model.OverviewSignals) {
	out.State = model.BriefStateCalm
	// 没有事件不等于一切正常：有异常信号（还没到开事件的程度）或有入口没达标时，标题、色调、徽章都不说「一切正常」
	anomalies := risk != nil && risk.AnomalyCount > 0
	ingressDown := sig.IngressTotal > 0 && sig.IngressHealthy < sig.IngressTotal
	switch {
	case anomalies:
		out.Title = model.NewPhrase(CodeBriefCalmAnomalies, map[string]any{"count": risk.AnomalyCount})
	case ingressDown:
		out.Title = model.NewPhrase(CodeBriefCalmIngress, map[string]any{"count": sig.IngressTotal - sig.IngressHealthy, "total": sig.IngressTotal})
	case risk != nil && risk.TotalEntities > 0:
		out.Title = model.NewPhrase(CodeBriefCalm, map[string]any{"entities": risk.TotalEntities})
	default:
		out.Title = model.NewPhrase(CodeBriefCalmPlain, nil)
	}
	out.Tone, out.Pill = model.ToneOK, model.BriefPillAllClear
	if anomalies || ingressDown {
		out.Tone, out.Pill = model.ToneWarn, model.BriefPillWatch
	}
	if sig.IngressTotal > 0 {
		out.Body = append(out.Body, model.NewPhrase(CodeBriefIngressStatus, map[string]any{"healthy": sig.IngressHealthy, "total": sig.IngressTotal}))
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
