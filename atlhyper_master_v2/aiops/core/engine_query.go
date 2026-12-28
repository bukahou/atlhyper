// engine_query.go 引擎的查询方法：依赖图、基线、风险、事件。

package core

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// ==================== 查询方法 ====================

// GetGraph 获取指定集群的依赖图
func (e *engine) GetGraph(clusterID string) *aiops.DependencyGraph {
	return e.corr.GetGraph(clusterID)
}

// GetGraphTrace 追踪指定实体的上下游链路
func (e *engine) GetGraphTrace(clusterID, fromKey, direction string, maxDepth int) *aiops.TraceResult {
	return e.corr.Trace(clusterID, fromKey, direction, maxDepth)
}

// GetBaseline 获取指定实体的基线状态
func (e *engine) GetBaseline(clusterID, entityKey string) *aiops.EntityBaseline {
	return e.stateManager.GetStates(clusterID, entityKey)
}

// GetClusterRisk 获取集群风险评分
func (e *engine) GetClusterRisk(clusterID string) *aiops.ClusterRisk {
	return e.scorer.GetClusterRisk(clusterID)
}

// GetEntityRisks 获取实体风险列表
func (e *engine) GetEntityRisks(clusterID, sortBy string, limit int) []*aiops.EntityRisk {
	return e.scorer.GetEntityRisks(clusterID, sortBy, limit)
}

// GetEntityRisk 获取单个实体的风险详情
func (e *engine) GetEntityRisk(clusterID, entityKey string) *aiops.EntityRiskDetail {
	entityRisk := e.scorer.GetEntityRisk(clusterID, entityKey)
	if entityRisk == nil {
		return nil
	}

	// 获取该实体的异常指标
	var metrics []*aiops.AnomalyResult
	e.anomalyMu.RLock()
	for _, a := range e.anomalyCache[clusterID] {
		if a.EntityKey == entityKey {
			metrics = append(metrics, a)
		}
	}
	e.anomalyMu.RUnlock()

	// 获取传播路径
	propagation := e.scorer.GetPropagationPaths(clusterID, entityKey)

	// 构建因果树：以查询实体为中心，BFS 依赖图，收集关联异常实体
	causalTree := e.buildCausalTree(clusterID, entityKey)

	return &aiops.EntityRiskDetail{
		EntityRisk:  *entityRisk,
		Metrics:     metrics,
		Propagation: propagation,
		CausalTree:  causalTree,
	}
}

// GetIncidents 查询事件列表
func (e *engine) GetIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	list, total, err := e.incidentStore.GetIncidents(ctx, opts)
	if err == nil {
		withClearing(e.clearing(), list, e.clockNow())
		withEvidenceGaps(e.sm, list)
	}
	return list, total, err
}

// OpenIncidents 见 aiops.Engine
func (e *engine) OpenIncidents(ctx context.Context) ([]*aiops.Incident, error) {
	return e.incidentStore.OpenIncidents(ctx)
}

// IncidentClearingSince 见 aiops.Engine：与事件页同一个判断（clearing）
func (e *engine) IncidentClearingSince(clusterID, subjectKey, incidentID string) (time.Time, bool) {
	since, _, ok := e.clearing().ClearingOf(clusterID, subjectKey, incidentID)
	return since, ok
}

// IncidentRecoveryStartedAt 事件最近一次进入恢复观察的时刻
func (e *engine) IncidentRecoveryStartedAt(ctx context.Context, incidentID string) (time.Time, bool) {
	return e.incidentStore.RecoveryStartedAt(ctx, incidentID)
}

// GetIncidentDetail 获取事件详情（没有这起事件为 nil, nil）
func (e *engine) GetIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error) {
	detail, err := e.incidentStore.GetIncident(ctx, incidentID)
	if err != nil || detail == nil {
		return nil, err
	}
	withClearing(e.clearing(), []*aiops.Incident{&detail.Incident}, e.clockNow())
	withEvidenceGaps(e.sm, []*aiops.Incident{&detail.Incident})
	return detail, e.withNewUsual(ctx, detail)
}

// IncidentLinks 见 aiops.Engine
func (e *engine) IncidentLinks(ctx context.Context, clusterID, incidentID string) (*aiops.IncidentLinkRef, []aiops.IncidentLinkRef) {
	if e.incidentStore == nil {
		return nil, nil
	}
	return e.incidentStore.IncidentLinks(ctx, clusterID, incidentID)
}

// GetClusterRiskSeries 集群风险分 since 之后每分钟的点
func (e *engine) GetClusterRiskSeries(ctx context.Context, clusterID string, since time.Time) ([]aiops.RiskPoint, error) {
	if e.riskRepo == nil {
		return []aiops.RiskPoint{}, nil
	}
	rows, err := e.riskRepo.ListSince(ctx, clusterID, since)
	if err != nil {
		return nil, fmt.Errorf("读集群 %s 的风险分历史: %w", clusterID, err)
	}
	out := make([]aiops.RiskPoint, len(rows))
	for i, p := range rows {
		out[i] = aiops.RiskPoint{At: p.At, Score: p.Score}
	}
	return out, nil
}

// GetIncidentSignals 事件里每个成员各自的异常指标
func (e *engine) GetIncidentSignals(ctx context.Context, incidentID string) ([]aiops.MemberSignal, error) {
	return e.incidentStore.MemberSignals(ctx, incidentID)
}

// IncidentSegments 见 aiops.Engine
func (e *engine) IncidentSegments(ctx context.Context, incidentID string) ([]aiops.IncidentSegment, error) {
	return e.incidentStore.IncidentSegments(ctx, incidentID)
}

// GetIncidentStats 获取事件统计
func (e *engine) GetIncidentStats(ctx context.Context, clusterID string, since time.Time) *aiops.IncidentStats {
	return e.incidentStore.GetStats(ctx, clusterID, since)
}

// GetIncidentPatterns 获取历史事件模式
func (e *engine) GetIncidentPatterns(ctx context.Context, clusterID, entityKey string, since time.Time) ([]*aiops.IncidentPattern, error) {
	return e.incidentStore.GetPatterns(ctx, clusterID, entityKey, since)
}
