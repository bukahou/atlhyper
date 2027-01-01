package insight

import (
	"context"
	"errors"
	"time"

	"AtlHyper/common/logger"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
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
	calmSource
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
	out := briefOf(ov, st.detail, st.restarts, sig, now)
	out.Lead, out.Others, out.OthersMore = st.lead, st.others, st.othersMore
	if out.State == model.BriefStateCalm {
		b.calm(ctx, clusterID, out, calmInput{ov: ov, risk: risk, sig: sig, slo: sloSum}, now, failed)
	}
	if missing != nil {
		out.Unavailable = missing
	}
	return out, nil
}

// briefOf 两种简报共有的部分，加上出事时的那几句（纯函数）。restarts 为 nil = 没有近期重启过的成员 Pod（或读不到），不说重启那句
func briefOf(ov *model.IncidentsOverview, detail *aiops.IncidentDetail, restarts *memberRestarts, sig *model.OverviewSignals, now time.Time) *model.OverviewBrief {
	out := &model.OverviewBrief{State: model.BriefStateCalm, GeneratedAt: now.UTC().Format(time.RFC3339), Basis: sig.Basis, Body: []model.Phrase{}, Others: []model.IncidentRow{}, Unavailable: []string{}}
	if out.Basis == nil {
		out.Basis = []string{}
	}
	if ov != nil && ov.Active > 0 && ov.ActiveLead != nil {
		incidentBrief(out, ov, detail, restarts)
	}
	return out
}

func plainPhrases(codes ...string) []model.Phrase {
	out := make([]model.Phrase, len(codes))
	for i, c := range codes {
		out[i] = model.NewPhrase(c, nil)
	}
	return out
}
