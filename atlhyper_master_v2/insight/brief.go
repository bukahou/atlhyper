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
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// BriefSource 总览简报的数据（service.Query 满足）：除了调查结论，都是总览同样权限能看到的
type BriefSource interface {
	GetIncidentsOverview(ctx context.Context, clusterID string, loc *time.Location, now time.Time) (*model.IncidentsOverview, error)
	GetAIOpsIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error)
	GetAIOpsClusterRisk(ctx context.Context, clusterID string) (*aiops.ClusterRisk, error)
	GetOverviewSignals(ctx context.Context, clusterID string) (*model.OverviewSignals, error)
	GetIncidentInvestigation(ctx context.Context, incidentID string, allow func(permission string) bool) (*model.IncidentInvestigation, error)
	// GetPods 当前快照里的 Pod（成员 Pod 上一次重启的时刻从容器状态读）
	GetPods(ctx context.Context, clusterID string, opts model.PodQueryOpts) ([]cluster.Pod, error)
	// GetSLOSummary 各入口按目标窗口达标与否的汇总（与 SLO 页顶上的四个数同一份）
	GetSLOSummary(ctx context.Context, clusterID string) (*model.SLOSummary, error)
}

// BriefBuilder 生成总览简报（网关只认它）。withInvestigation：调用人有 ai.analyze，有事件时多一句调查定的根因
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
	var detail *aiops.IncidentDetail
	var restarts *memberRestarts
	var findings []model.Phrase
	if ov != nil && ov.Active > 0 && ov.ActiveLead != nil {
		if detail, err = b.src.GetAIOpsIncidentDetail(ctx, ov.ActiveLead.ID); err != nil {
			failed(model.BriefPartIncidentDetail, err)
			detail = nil
		}
		if detail != nil && hasPodMember(detail) {
			if pods, err := b.src.GetPods(ctx, clusterID, model.PodQueryOpts{}); err != nil {
				failed(model.BriefPartIncidentDetail, err)
			} else {
				restarts = recentMemberRestarts(detail, pods, now.Add(-RecentTerminationWindow))
			}
		}
		if withInvestigation {
			inv, err := b.src.GetIncidentInvestigation(ctx, ov.ActiveLead.ID, nil) // 只用结论，不用步骤
			if err != nil {
				failed(model.BriefPartInvestigation, err)
			} else {
				findings = findingPhrases(inv, detail)
			}
		}
	}
	out := briefOf(ov, detail, restarts, risk, sig, sloSum, now)
	if out.State == model.BriefStateIncident {
		out.Body = append(out.Body, findings...)
	}
	if ov == nil && slices.Contains(missing, model.BriefPartIncidents) {
		unknownBrief(out, sig)
	}
	if missing != nil {
		out.Unavailable = missing
	}
	return out, nil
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

// briefOf 规则本身（纯函数）。restarts 为 nil = 没有近期重启过的成员 Pod（或读不到），不说重启那句；sloSum 为 nil = 入口达标情况没读到（不说入口那句）
func briefOf(ov *model.IncidentsOverview, detail *aiops.IncidentDetail, restarts *memberRestarts, risk *aiops.ClusterRisk, sig *model.OverviewSignals, sloSum *model.SLOSummary, now time.Time) *model.OverviewBrief {
	grid := kpiGrid(sig, now)
	out := &model.OverviewBrief{GeneratedAt: now.UTC().Format(time.RFC3339), Basis: sig.Basis, Body: []model.Phrase{}, Minutes: make([]string, len(grid)), KPIs: briefKPIs(sig, risk, grid, now),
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

// incidentBrief 说的是 ActiveLead（开始最早的进行中事件，归在还在进行的源头下 / 是同组组员时取源头 / 代表）：
// 标题、右边的链（IncidentID）、详情与调查结论都取它的
func incidentBrief(out *model.OverviewBrief, ov *model.IncidentsOverview, detail *aiops.IncidentDetail, restarts *memberRestarts) {
	first := ov.ActiveLead
	out.State = model.BriefStateIncident
	out.Pill = model.BriefPillIncident
	out.IncidentID = &first.ID
	out.Tone = model.ToneWarn
	if severity.Rank(first.Severity) >= severity.Rank(severity.High) {
		out.Tone = model.ToneCrit
	}
	out.Title = model.NewPhrase(CodeBriefIncidentPlain, map[string]any{"subject": first.SubjectName})
	if detail != nil && detail.Clearing != nil {
		// 风险已回落、正在确认：不再说「进行中」，正文第一句写还要多久（秒数由后端给）
		out.Pill, out.Tone = model.BriefPillClearing, model.ToneWarn
		out.Body = append(out.Body, model.NewPhrase(CodeBriefIncidentClearing, map[string]any{"remainingSeconds": detail.Clearing.RemainingSeconds}))
	}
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
		if restarts != nil {
			out.Body = append(out.Body, model.NewPhrase(CodeBriefIncidentRestarts,
				map[string]any{"pods": restarts.pods, "count": restarts.restarts, "span": int(RecentTerminationWindow / time.Second)}))
		}
	}
	// 是源头 / 同组代表时，标题改说归到它下面（同时出问题）的几起：源头的说法优先（因果），其次同组
	switch {
	case first.Impacted > 0:
		out.Title = model.NewPhrase(CodeBriefIncidentGroup, map[string]any{"root": first.SubjectName, "impacted": first.Impacted})
	case first.CoGroupOthers > 0:
		out.Title = model.NewPhrase(CodeBriefIncidentCoGroup, map[string]any{"subject": first.SubjectName, "others": first.CoGroupOthers})
	}
	if ov.Active > 1 {
		out.Body = append(out.Body, model.NewPhrase(CodeBriefIncidentMore, map[string]any{"count": ov.Active - 1}))
	}
	out.Suggestions = phrases(CodeAskHowToFix, CodeAskWhoElseAffected, CodeAskHappenedBefore)
}

// learningFor 开始看一个集群之后多久以内算「刚开始看」：和平时比要先学满 aiops.ColdStartMinCount 次采样，快照十几到几十秒一份，约半小时到一小时
const learningFor = time.Hour

// learning 刚开始看这个集群：没有「平时」可比，不能说都在平时的范围内
func learning(ov *model.IncidentsOverview, now time.Time) bool {
	if ov == nil || ov.WatchedSince == nil {
		return false
	}
	since, err := time.Parse(time.RFC3339, *ov.WatchedSince)
	return err == nil && now.Sub(since) < learningFor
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
