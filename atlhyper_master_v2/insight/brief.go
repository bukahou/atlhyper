package insight

import (
	"context"
	"errors"
	"slices"
	"time"

	"AtlHyper/common/logger"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// BriefSource 总览简报的数据（service.Query 满足）：除了调查结论，都是总览同样权限能看到的
type BriefSource interface {
	GetIncidentsOverview(ctx context.Context, clusterID string, loc *time.Location, now time.Time) (*model.IncidentsOverview, error)
	GetAIOpsIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error)
	GetAIOpsClusterRisk(ctx context.Context, clusterID string) (*aiops.ClusterRisk, error)
	GetOverviewSignals(ctx context.Context, clusterID string) (*model.OverviewSignals, error)
	// GetAIOpsIncidents、GetIncidentCauses 还在进行的各起，与它们的「为什么」（与事件列表同一份）
	GetAIOpsIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error)
	GetIncidentCauses(ctx context.Context, clusterID string, incidentIDs []string) (map[string]*model.IncidentCause, error)
	GetIncidentInvestigation(ctx context.Context, incidentID string, allow func(permission string) bool) (*model.IncidentInvestigation, error)
	// GetPods 当前快照里的 Pod（成员 Pod 上一次重启的时刻从容器状态读）
	GetPods(ctx context.Context, clusterID string, opts model.PodQueryOpts) ([]cluster.Pod, error)
	// GetSLOSummary 各入口按目标窗口达标与否的汇总（与 SLO 页顶上的四个数同一份）
	GetSLOSummary(ctx context.Context, clusterID string) (*model.SLOSummary, error)
}

// BriefBuilder 生成总览简报（网关只认它）。withInvestigation：调用人有 ai.analyze，有事件时多为什么、怎么办那两句的文字
type BriefBuilder interface {
	// Brief now 带看的人的时区：事件那一段的「最近 7 天」按它的日历切（与事件页的汇总同一个算法）；其余时刻一律按 UTC 写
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
	ov, err := b.src.GetIncidentsOverview(ctx, clusterID, now.Location(), now)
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
	var st incidentStory
	if ov != nil && ov.Active > 0 && ov.ActiveLead != nil {
		ov, st = b.incidentStory(ctx, clusterID, ov, now, withInvestigation, failed)
	}
	out := briefOf(ov, st.detail, st.restarts, risk, sig, sloSum, now)
	out.Lead, out.Others, out.OthersMore = st.lead, st.others, st.othersMore
	if ov == nil && slices.Contains(missing, model.BriefPartIncidents) {
		unknownBrief(out, sig)
	}
	if missing != nil {
		out.Unavailable = missing
	}
	return out, nil
}

// briefOf 规则本身（纯函数）。restarts 为 nil = 没有近期重启过的成员 Pod（或读不到），不说重启那句；sloSum 为 nil = 入口达标情况没读到（不说入口那句）
func briefOf(ov *model.IncidentsOverview, detail *aiops.IncidentDetail, restarts *memberRestarts, risk *aiops.ClusterRisk, sig *model.OverviewSignals, sloSum *model.SLOSummary, now time.Time) *model.OverviewBrief {
	grid := kpiGrid(sig, now)
	out := &model.OverviewBrief{GeneratedAt: now.UTC().Format(time.RFC3339), Basis: sig.Basis, Body: []model.Phrase{}, Others: []model.IncidentRow{}, Minutes: make([]string, len(grid)), KPIs: briefKPIs(sig, risk, grid, now),
		Unavailable: []string{}}
	if out.Basis == nil {
		out.Basis = []string{}
	}
	for i, m := range grid {
		out.Minutes[i] = m.Format(time.RFC3339)
	}
	if n := len(grid); n > 0 {
		end := grid[n-1].Add(time.Minute) // 每格是一分钟的开始，最后一格算到它的末尾
		out.Window = model.WindowBetween(grid[0], end)
	}
	if ov != nil && ov.Active > 0 && ov.ActiveLead != nil {
		incidentBrief(out, ov, detail, restarts)
	} else {
		calmBrief(out, ov, risk, sig, sloSum, now)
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
		if p.Code != CodeBriefQuietWeek && p.Code != CodeBriefQuietSince && p.Code != CodeBriefRecentIncidents && p.Code != CodeBriefRecentIncidentsRecovering {
			body = append(body, p)
		}
	}
	out.Body = body
}

func calmBrief(out *model.OverviewBrief, ov *model.IncidentsOverview, risk *aiops.ClusterRisk, sig *model.OverviewSignals, sloSum *model.SLOSummary, now time.Time) {
	out.State = model.BriefStateCalm
	// 没有事件不等于一切正常：有异常信号（还没到开事件的程度）或有入口没达标时，标题、色调、徽章都不说「一切正常」。
	// 入口达不达标与 SLO 页同一份汇总：按各入口的目标窗口，只数判得出的（目标窗口里有请求）
	anomalies := risk != nil && risk.AnomalyCount > 0
	ingressDown := sloSum != nil && sloSum.Judged > 0 && sloSum.Passing < sloSum.Judged
	switch {
	case anomalies:
		out.Title = model.NewPhrase(CodeBriefCalmAnomalies, map[string]any{"count": risk.AnomalyCount})
		out.Anomalies = namedAnomalies(risk, sig)
	case ingressDown:
		out.Title = model.NewPhrase(CodeBriefCalmIngress, map[string]any{"count": sloSum.Judged - sloSum.Passing, "total": sloSum.Judged})
	case risk != nil && risk.TotalEntities > 0:
		out.Title = model.NewPhrase(CodeBriefCalm, map[string]any{"entities": risk.TotalEntities})
	default:
		out.Title = model.NewPhrase(CodeBriefCalmPlain, nil)
	}
	out.Tone, out.Pill = model.ToneOK, model.BriefPillAllClear
	switch {
	case anomalies || ingressDown:
		out.Tone, out.Pill = model.ToneWarn, model.BriefPillWatch
	case learning(ov, now):
		out.Title = model.NewPhrase(CodeBriefCalmLearning, map[string]any{"at": *ov.WatchedSince})
		out.Pill = model.BriefPillLearning
	}
	if sloSum != nil && sloSum.Judged > 0 {
		out.Body = append(out.Body, model.NewPhrase(CodeBriefIngressStatus, map[string]any{"healthy": sloSum.Passing, "total": sloSum.Judged, ParamSpan: TargetSpanParam(sloSum.WindowDays)}))
	}
	if ov != nil {
		out.Since = ov.LastResolvedAt
		switch {
		case ov.Last7d > 0 && ov.MTTR.Lost > 0:
			// 有失联关闭的：不说「都已恢复」（关闭不等于恢复，aiops.ClosedLost）
			out.Body = append(out.Body, model.NewPhrase(CodeBriefRecentIncidentsLost, map[string]any{"count": ov.Last7d, "lost": ov.MTTR.Lost}))
		case ov.Last7d > 0 && ov.MTTR.NewUsual > 0:
			// 有人认作新的平时的：没有恢复
			out.Body = append(out.Body, model.NewPhrase(CodeBriefRecentIncidentsNewUsual, map[string]any{"count": ov.Last7d, "accepted": ov.MTTR.NewUsual}))
		case ov.Last7d > 0 && ov.MTTR.Recovering > 0:
			// 有还在恢复观察的：风险回落了，但观察期没满，不说「都已恢复」
			out.Body = append(out.Body, model.NewPhrase(CodeBriefRecentIncidentsRecovering, map[string]any{"count": ov.Last7d, "recovering": ov.MTTR.Recovering}))
		case ov.Last7d > 0:
			out.Body = append(out.Body, model.NewPhrase(CodeBriefRecentIncidents, map[string]any{"count": ov.Last7d}))
		case ov.WatchedSince != nil:
			out.Body = append(out.Body, model.NewPhrase(CodeBriefQuietSince, map[string]any{"at": *ov.WatchedSince}))
		default:
			out.Body = append(out.Body, model.NewPhrase(CodeBriefQuietWeek, nil))
		}
	}
	if sig.Tightest != nil {
		out.Body = append(out.Body, model.NewPhrase(CodeBriefTightestNode, map[string]any{"node": sig.Tightest.Name, "pct": sig.Tightest.MemPct}))
	}
	out.Suggestions = phrases(CodeAskLast24h, CodeAskTightestNode, CodeAskErrorBudget)
}

// namedAnomalies 点名有异常信号的对象（风险最高的在前），其余给个数
func namedAnomalies(risk *aiops.ClusterRisk, sig *model.OverviewSignals) *model.BriefAnomalies {
	out := &model.BriefAnomalies{Items: make([]model.BriefEntity, 0, len(risk.Anomalies)), More: risk.AnomalyCount - len(risk.Anomalies)}
	for _, a := range risk.Anomalies {
		e := model.BriefEntity{Type: a.EntityType, Namespace: a.Namespace, Name: a.Name}
		if a.EntityType == "ingress" {
			e.Host = sig.EntryHosts[slo.ServiceKey(a.Namespace, a.Name)]
		}
		out.Items = append(out.Items, e)
	}
	return out
}

func phrases(codes ...string) []model.Phrase {
	out := make([]model.Phrase, len(codes))
	for i, c := range codes {
		out[i] = model.NewPhrase(c, nil)
	}
	return out
}
