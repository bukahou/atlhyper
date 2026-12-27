// atlhyper_master_v2/service/query/aiops.go
// AIOps 查询实现
package query

import (
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/alertcond"
	"AtlHyper/atlhyper_master_v2/database"
)

// MemoryNearLimit 见 service.QueryNearLimit
func (q *AIOpsQuery) MemoryNearLimit(clusterID string) []aiops.MemoryNearLimit {
	if q.aiopsEngine == nil {
		return nil
	}
	return q.aiopsEngine.MemoryNearLimit(clusterID)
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
	base := aiops.IncidentQueryOpts{ClusterID: clusterID, Grouped: grouped, Limit: 1, Expected: aiops.ExpectedExclude}
	for _, c := range []struct {
		dst *int
		set func(*aiops.IncidentQueryOpts)
	}{
		{&out.All, func(*aiops.IncidentQueryOpts) {}},
		{&out.Active, func(o *aiops.IncidentQueryOpts) { o.Phase = aiops.PhaseActive }},
		{&out.Resolved, func(o *aiops.IncidentQueryOpts) { o.Phase = aiops.PhaseResolved }},
		{&out.Unowned, func(o *aiops.IncidentQueryOpts) { o.Unowned = true }},
		{&out.PostmortemPending, func(o *aiops.IncidentQueryOpts) { o.PostmortemPending = true }},
		{&out.Unclear, func(o *aiops.IncidentQueryOpts) { o.Unclear = true }},
		{&out.Repeated, func(o *aiops.IncidentQueryOpts) { o.Repeated = true }},
		{&out.Expected, func(o *aiops.IncidentQueryOpts) { o.Expected = aiops.ExpectedOnly }},
	} {
		opts := base
		c.set(&opts)
		opts, _, err := q.withListRules(ctx, withPostmortemRules(opts))
		if err != nil {
			return nil, err
		}
		_, total, err := q.aiopsEngine.GetIncidents(ctx, opts)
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
	opts, repeats, err := q.withListRules(ctx, withPostmortemRules(opts))
	if err != nil {
		return nil, 0, err
	}
	list, total, err := q.aiopsEngine.GetIncidents(ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	for _, inc := range list {
		if r, ok := repeats[inc.ID]; ok {
			inc.Repeat = &r
		}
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
	if err := q.withPlansToVerify(ctx, list); err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// GetAIOpsIncidentDetail 获取事件详情：事件存储给出记录与证据，这里再按当前快照补上成员状态与影响数字
func (q *AIOpsQuery) GetAIOpsIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	detail, err := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	if detail != nil {
		if err := q.withOwners(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
		if err := q.withPlansToVerify(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
		if err := q.withConditionNames(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
		if err := q.withPostmortems(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
	}
	if detail != nil {
		// 快照读不到不影响详情本身：成员状态与影响数字留空
		if snap := q.snapshotOf(detail.ClusterID); snap != nil {
			enrichIncidentDetail(detail, snap)
		}
		detail.Moments = q.momentsOf(ctx, detail)
		state, err := q.investigationState(ctx, incidentID)
		if err != nil {
			return nil, err
		}
		detail.InvestigationState = state
		detail.Verdict = aiops.VerdictOf(detail) // 成员数与影响数字补完之后再选模板
		detail.RootNote = aiops.RootNoteOf(detail)
		detail.Similar = q.similarIncidents(ctx, detail)
		detail.Showcase = aiops.ShowcaseOf(detail)
	}
	return detail, nil
}

// 「以前出过类似的」：往前看几天、列最近几起
const (
	similarWindowDays = 30
	similarRecent     = 5
)

// similarIncidents 同一主体在这起开始前 similarWindowDays 天里出过的事件（不含这一起与它之后的）；
// 读库失败时为 nil（页面说读不到，不说成以前没出过），详情本身照给
func (q *AIOpsQuery) similarIncidents(ctx context.Context, detail *aiops.IncidentDetail) *aiops.IncidentSimilar {
	patterns, err := q.aiopsEngine.GetIncidentPatterns(ctx, detail.ClusterID, detail.Subject, detail.StartedAt.AddDate(0, 0, -similarWindowDays))
	if err != nil {
		chainLog.Warn("读同一主体的历史事件失败", "incident", detail.ID, "err", err)
		return nil
	}
	var past []*aiops.Incident
	for _, p := range patterns {
		for _, inc := range p.Incidents {
			if inc != nil && inc.ID != detail.ID && inc.StartedAt.Before(detail.StartedAt) {
				past = append(past, inc)
			}
		}
	}
	return similarOf(past, similarWindowDays)
}

var chainLog = logger.Module("Chain")

// aiopsLog 事件的其余查询：只缺一部分、照样给结果的地方留一条
var aiopsLog = logger.Module("AIOpsQuery")

// GetAIOpsIncidentStats 获取事件统计
func (q *AIOpsQuery) GetAIOpsIncidentStats(ctx context.Context, clusterID string, since time.Time) (*aiops.IncidentStats, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	return q.aiopsEngine.GetIncidentStats(ctx, clusterID, since), nil
}

// SummarizeIncident AI 增强：生成事件摘要
func (q *AIOpsQuery) SummarizeIncident(ctx context.Context, incidentID string) (*enricher.SummarizeResponse, error) {
	if q.aiopsAI == nil {
		return nil, fmt.Errorf("AI 增强服务未启用")
	}
	return q.aiopsAI.Summarize(ctx, incidentID)
}

// ==================== AI Report ====================

// ConditionTargetDescriber 告警条件盯的对象（alertcond.Service 满足）
type ConditionTargetDescriber interface {
	DescribeTarget(ctx context.Context, conditionID string) (*model.ConditionTargetView, error)
}

// GetIncidentConditionTarget 条件开的事件：条件盯的对象（内容完整，给谁看由调用方按 traces.read 用 ForReader 裁）；
// 不是条件开的、或没接上条件时为 nil；条件已删除为 Deleted，读不到为 Unavailable
func (q *AIOpsQuery) GetIncidentConditionTarget(ctx context.Context, inc *aiops.Incident) *model.ConditionTargetView {
	if q.targets == nil || inc == nil {
		return nil
	}
	return alertcond.DescribeIncidentTarget(ctx, q.targets, inc.Source, inc.ConditionID)
}

// auditIncidentKinds 审计里对象是事件编号的几类（处理人、复盘、执行 AI 分析）
var auditIncidentKinds = map[string]bool{"incident_owner": true, "incident_new_usual": true, "incident_postmortem": true, "ai_analysis": true}

// auditPlanKind 审计里对象是方案的一类（执行、留下的对象是方案编号；新建记的是方案要改的对象，查不到方案，照写原样）
const auditPlanKind = "action_plan"

// AuditTargetNames 审计「对象」一栏只记了编号的告警条件、事件与方案 → 条件名（withConditionNames 为假时不给）、事件主体与方案标题；
// 查不到的（条件已删、事件已清理、方案已清理）不在结果里，页面照写编号。一页几十行、编号多有重复，同一个只查一次
func (q *AIOpsQuery) AuditTargetNames(ctx context.Context, targets []database.AuditTarget, withConditionNames bool) map[database.AuditTarget]model.AuditTargetName {
	out := map[database.AuditTarget]model.AuditTargetName{}
	seen := map[database.AuditTarget]bool{}
	for _, t := range targets {
		if seen[t] || t.Name == "" {
			continue
		}
		seen[t] = true
		switch {
		case t.Kind == "alert_condition" && withConditionNames && q.conditions != nil:
			if c, err := q.conditions.Get(ctx, t.Name); err == nil && c != nil {
				out[t] = model.AuditTargetName{Name: c.Name}
			}
		case auditIncidentKinds[t.Kind] && q.aiopsEngine != nil:
			d, err := q.aiopsEngine.GetIncidentDetail(ctx, t.Name)
			if err != nil {
				aiopsLog.Warn("读审计对象里的事件失败，只写编号", "incident", t.Name, "err", err)
			}
			if d != nil {
				name := d.SubjectName
				if d.SubjectNamespace != "" {
					name = d.SubjectNamespace + "/" + d.SubjectName
				}
				out[t] = model.AuditTargetName{Name: name, SubjectType: d.SubjectType}
			}
		case t.Kind == auditPlanKind && t.Namespace == "" && q.planTitles != nil:
			if p, err := q.planTitles.Get(ctx, t.Name); err == nil && p != nil && p.Title != "" {
				out[t] = model.AuditTargetName{Name: p.Title}
			}
		}
	}
	return out
}
