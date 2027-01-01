// Package ownrecords AtlHyper 自己不在链路里的工具调用与沿用结论的次数，从审计表与事件时间线读。「AI 应用」页按工具那一栏用
package ownrecords

import (
	"context"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/services/genai"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// dbRecords genai.OwnRecords 的实现：审计表与事件时间线
type dbRecords struct {
	repo database.AIToolStatsRepository
}

// NewOwnRecords AtlHyper 自己不在链路里的记录，从库里读
func NewOwnRecords(repo database.AIToolStatsRepository) genai.OwnRecords {
	return dbRecords{repo: repo}
}

// MCPToolCalls 审计里经 MCP 的工具调用（MCP 每次调用都记审计）
func (r dbRecords) MCPToolCalls(ctx context.Context, q model.GenAIOwnQuery) ([]model.GenAIMCPCall, error) {
	source, resource := toolbase.AuditKeysOf(toolbase.ChannelMCP)
	rows, err := r.repo.CountToolCalls(ctx, database.AuditToolCallQuery{Source: source, Resource: resource, ClusterID: q.ClusterID, Since: q.From, Until: q.To})
	if err != nil {
		return nil, err
	}
	out := make([]model.GenAIMCPCall, 0, len(rows))
	for _, row := range rows {
		tool, ok := toolbase.ToolOfAuditPath(row.Path)
		if !ok {
			continue
		}
		out = append(out, model.GenAIMCPCall{Tool: tool, ErrorType: toolbase.ErrorTypeOf(row.Code), DurationMs: row.DurationMs, Count: row.Count, ResultChars: row.ResultChars, Sized: row.Sized})
	}
	return out, nil
}

// ReusedConclusions 时间线里「沿用上一份结论」的那几条
func (r dbRecords) ReusedConclusions(ctx context.Context, q model.GenAIOwnQuery) (model.GenAIReusedConclusions, error) {
	got, err := r.repo.SumReusedConclusions(ctx, q.ClusterID, aiops.TimelineInvestigationSkipped, aiops.InvestigationSkipFreshConclusion, q.From, q.To)
	return model.GenAIReusedConclusions{Count: got.Count, Tokens: got.Tokens}, err
}
