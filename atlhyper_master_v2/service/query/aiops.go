// atlhyper_master_v2/service/query/aiops.go
// AIOps 查询实现
package query

import (
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/service/query/chain"
	"AtlHyper/model_v3/cluster"
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/database"
)

// GetAIOpsGraph 获取指定集群的依赖图
func (q *AIOpsQuery) GetAIOpsGraph(ctx context.Context, clusterID string) (*aiops.DependencyGraph, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	return q.aiopsEngine.GetGraph(clusterID), nil
}

// GetAIOpsGraphTrace 追踪指定实体的上下游链路
func (q *AIOpsQuery) GetAIOpsGraphTrace(ctx context.Context, clusterID, fromKey, direction string, maxDepth int) (*aiops.TraceResult, error) {
	if q.aiopsEngine == nil {
		return &aiops.TraceResult{}, nil
	}
	return q.aiopsEngine.GetGraphTrace(clusterID, fromKey, direction, maxDepth), nil
}

// GetAIOpsBaseline 获取指定实体的基线状态
func (q *AIOpsQuery) GetAIOpsBaseline(ctx context.Context, clusterID, entityKey string) (*aiops.EntityBaseline, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	return q.aiopsEngine.GetBaseline(clusterID, entityKey), nil
}

// GetAIOpsClusterRisk 获取集群风险评分，附最近 1 小时每分钟的风险分
func (q *AIOpsQuery) GetAIOpsClusterRisk(ctx context.Context, clusterID string) (*aiops.ClusterRisk, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	current := q.aiopsEngine.GetClusterRisk(clusterID)
	if current == nil {
		return nil, nil
	}
	series, err := q.aiopsEngine.GetClusterRiskSeries(ctx, clusterID, time.Now().Add(-time.Hour))
	if err != nil {
		return nil, err
	}
	out := *current // 引擎返回的是它内部的那份，不改它
	out.Series = series
	return &out, nil
}

// GetAIOpsEntityRisks 获取实体风险列表
func (q *AIOpsQuery) GetAIOpsEntityRisks(ctx context.Context, clusterID, sortBy string, limit int) ([]*aiops.EntityRisk, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	return q.aiopsEngine.GetEntityRisks(clusterID, sortBy, limit), nil
}

// GetAIOpsEntityRisk 获取单个实体的风险详情
func (q *AIOpsQuery) GetAIOpsEntityRisk(ctx context.Context, clusterID, entityKey string) (*aiops.EntityRiskDetail, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	return q.aiopsEngine.GetEntityRisk(clusterID, entityKey), nil
}

// withPostmortemRules 「等复盘」筛选的规则出自复盘模型：没完成的状态、默认要复盘的严重度
func withPostmortemRules(opts aiops.IncidentQueryOpts) aiops.IncidentQueryOpts {
	if opts.PostmortemPending {
		opts.PostmortemPendingStatuses, opts.PostmortemRequiredSeverities = model.PostmortemPendingStatuses, model.PostmortemRequiredFor
	}
	return opts
}

// GetAIOpsIncidentCounts 见 service.QueryAIOps：每种筛选取一行，只用总数
func (q *AIOpsQuery) GetAIOpsIncidentCounts(ctx context.Context, clusterID string, grouped bool) (*aiops.IncidentCounts, error) {
	out := &aiops.IncidentCounts{}
	if q.aiopsEngine == nil {
		return out, nil
	}
	base := aiops.IncidentQueryOpts{ClusterID: clusterID, Grouped: grouped, Limit: 1}
	for _, c := range []struct {
		dst *int
		set func(*aiops.IncidentQueryOpts)
	}{
		{&out.All, func(*aiops.IncidentQueryOpts) {}},
		{&out.Active, func(o *aiops.IncidentQueryOpts) { o.Phase = aiops.PhaseActive }},
		{&out.Resolved, func(o *aiops.IncidentQueryOpts) { o.Phase = aiops.PhaseResolved }},
		{&out.Unowned, func(o *aiops.IncidentQueryOpts) { o.Unowned = true }},
		{&out.PostmortemPending, func(o *aiops.IncidentQueryOpts) { o.PostmortemPending = true }},
	} {
		opts := base
		c.set(&opts)
		_, total, err := q.aiopsEngine.GetIncidents(ctx, withPostmortemRules(opts))
		if err != nil {
			return nil, fmt.Errorf("统计事件个数: %w", err)
		}
		*c.dst = total
	}
	return out, nil
}

// GetAIOpsIncidents 查询事件列表
func (q *AIOpsQuery) GetAIOpsIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	if q.aiopsEngine == nil {
		return nil, 0, nil
	}
	opts = withPostmortemRules(opts)
	list, total, err := q.aiopsEngine.GetIncidents(ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	if err := q.withConditionNames(ctx, list); err != nil {
		return nil, 0, err
	}
	if err := q.withPostmortems(ctx, list); err != nil {
		return nil, 0, err
	}
	if err := q.withOwners(ctx, list); err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// withConditionNames 告警条件开立的事件补上条件的名字（条件表很小，一次读全）；没有接上条件表时不补
func (q *AIOpsQuery) withConditionNames(ctx context.Context, list []*aiops.Incident) error {
	if q.conditions == nil {
		return nil
	}
	need := false
	for _, inc := range list {
		need = need || inc.Source == database.IncidentSourceCondition
	}
	if !need {
		return nil
	}
	rows, err := q.conditions.List(ctx, "")
	if err != nil {
		return fmt.Errorf("读告警条件: %w", err)
	}
	names := make(map[string]string, len(rows))
	for _, r := range rows {
		names[r.ID] = r.Name
	}
	for _, inc := range list {
		if inc.Source == database.IncidentSourceCondition {
			inc.ConditionName = names[inc.ConditionID]
		}
	}
	return nil
}

// withPostmortems 补上复盘状态：有记录用记录的，没有按严重度推默认值；还在进行的事件为空串
func (q *AIOpsQuery) withPostmortems(ctx context.Context, list []*aiops.Incident) error {
	if q.postmortems == nil || len(list) == 0 {
		return nil
	}
	ids := make([]string, 0, len(list))
	for _, inc := range list {
		ids = append(ids, inc.ID)
	}
	statuses, err := q.postmortems.Statuses(ctx, ids)
	if err != nil {
		return fmt.Errorf("读复盘状态: %w", err)
	}
	for _, inc := range list {
		if inc.State != aiops.StateRecovery && inc.State != aiops.StateStable {
			continue
		}
		if st, ok := statuses[inc.ID]; ok {
			inc.PostmortemStatus = st
		} else {
			inc.PostmortemStatus = model.PostmortemDefaultStatus(inc.Severity)
		}
	}
	return nil
}

// withOwners 补上处理人（处理流程的表）；没有接上处理流程时不补
func (q *AIOpsQuery) withOwners(ctx context.Context, list []*aiops.Incident) error {
	if q.owners == nil || len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	for i, inc := range list {
		ids[i] = inc.ID
	}
	owners, err := q.owners.GetMany(ctx, ids)
	if err != nil {
		return fmt.Errorf("读事件的处理人: %w", err)
	}
	now := time.Now()
	for _, inc := range list {
		if o, ok := owners[inc.ID]; ok {
			inc.Owner = &aiops.IncidentOwner{UserID: o.UserID, Name: o.Name, ClaimedAt: o.ClaimedAt}
			continue
		}
		if q.deliveries == nil || (inc.State != aiops.StateWarning && inc.State != aiops.StateIncident) {
			continue
		}
		first, err := database.FirstDeliveredAt(ctx, q.deliveries, alert.IncidentFingerprint(inc.ID))
		if err != nil {
			return fmt.Errorf("读事件的送达记录: %w", err)
		}
		if !first.IsZero() {
			w := int64(now.Sub(first).Seconds())
			inc.WaitingSeconds = &w
		}
	}
	return nil
}

// GetAIOpsIncidentDetail 获取事件详情：事件存储给出记录与证据，这里再按当前快照补上成员状态与影响数字
func (q *AIOpsQuery) GetAIOpsIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	detail := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
	if detail != nil {
		if err := q.withOwners(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
		if err := q.withConditionNames(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
		if err := q.withPostmortems(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
	}
	if detail != nil && q.store != nil {
		// 快照读不到不影响详情本身：成员状态与影响数字留空
		if snap, err := q.store.GetSnapshot(detail.ClusterID); err == nil {
			enrichIncidentDetail(detail, snap)
		}
	}
	return detail, nil
}

// GetIncidentChain 一起事件的故障链：成员一环一行，配上快照里最近 1 小时的序列与各自开始出问题的时刻。
// 没有这起事件返回 ErrIncidentNotFound；快照读不到时照样给出各环，只是都没有曲线
func (q *AIOpsQuery) GetIncidentChain(ctx context.Context, incidentID string, now time.Time) (*model.IncidentChain, error) {
	c, _, err := q.incidentChain(ctx, incidentID, now)
	return c, err
}

// GetLaneEvidence 故障链一环（按实体键）的证据；事件没有返回 ErrIncidentNotFound，链里没有这一环返回 ErrLaneNotFound
func (q *AIOpsQuery) GetLaneEvidence(ctx context.Context, incidentID, entityKey string, now time.Time) (*model.LaneEvidence, error) {
	c, snap, err := q.incidentChain(ctx, incidentID, now)
	if err != nil {
		return nil, err
	}
	for i := range c.Lanes {
		if c.Lanes[i].Entity.Key == entityKey {
			return chain.Evidence(&c.Lanes[i], snap), nil
		}
	}
	return nil, model.ErrLaneNotFound
}

// incidentChain 组装故障链，连同用到的快照（读不到为 nil）
func (q *AIOpsQuery) incidentChain(ctx context.Context, incidentID string, now time.Time) (*model.IncidentChain, *cluster.ClusterSnapshot, error) {
	if q.aiopsEngine == nil {
		return nil, nil, model.ErrIncidentNotFound
	}
	detail := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
	if detail == nil {
		return nil, nil, model.ErrIncidentNotFound
	}
	signals, err := q.aiopsEngine.GetIncidentSignals(ctx, incidentID)
	if err != nil {
		return nil, nil, err
	}
	var snap *cluster.ClusterSnapshot
	if q.store != nil {
		if s, err := q.store.GetSnapshot(detail.ClusterID); err == nil {
			snap = s
		}
	}
	return chain.Build(ctx, detail, signals, snap, q.podSeries, now), snap, nil
}

// GetAIOpsIncidentStats 获取事件统计
func (q *AIOpsQuery) GetAIOpsIncidentStats(ctx context.Context, clusterID string, since time.Time) (*aiops.IncidentStats, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	return q.aiopsEngine.GetIncidentStats(ctx, clusterID, since), nil
}

// GetAIOpsIncidentPatterns 获取历史事件模式
func (q *AIOpsQuery) GetAIOpsIncidentPatterns(ctx context.Context, clusterID, entityKey string, since time.Time) ([]*aiops.IncidentPattern, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	return q.aiopsEngine.GetIncidentPatterns(ctx, clusterID, entityKey, since), nil
}

// SummarizeIncident AI 增强：生成事件摘要
func (q *AIOpsQuery) SummarizeIncident(ctx context.Context, incidentID string) (*enricher.SummarizeResponse, error) {
	if q.aiopsAI == nil {
		return nil, fmt.Errorf("AI 增强服务未启用")
	}
	return q.aiopsAI.Summarize(ctx, incidentID)
}

// ==================== AI Report ====================

// ListAIReports 查询事件的 AI 分析报告列表
func (q *AIOpsQuery) ListAIReports(ctx context.Context, incidentID string) ([]*database.AIReport, error) {
	return q.aiReportRepo.ListByIncident(ctx, incidentID)
}

// GetAIReport 获取单个 AI 报告详情
func (q *AIOpsQuery) GetAIReport(ctx context.Context, id int64) (*database.AIReport, error) {
	return q.aiReportRepo.GetByID(ctx, id)
}
