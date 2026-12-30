package query

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
)

// maxGenAIDailyRows 每天每个用途一行，7 天 × 几十个用途足够
const maxGenAIDailyRows = 5000

// buildGenAIDailyQuery 每天每个用途的调用次数、token 与最后一次调用：按 opts.TZ 的日历切天（空 = UTC），时区作为参数传
func buildGenAIDailyQuery(opts repository.GenAIQueryOptions) (string, []any) {
	calls, callArgs := buildGenAICallsQuery(opts)
	tz := opts.TZ
	if tz == "" {
		tz = "UTC"
	}
	q := fmt.Sprintf(`
		SELECT toDate(startedAt, ?) AS day, ServiceName, namespace, environment, agentName, if(agentName = '', entrySpan, '') AS entry,
		       count() AS calls, sum(tin + tout) AS tokens,
		       max(startedAt) AS lastAt, argMax(TraceId, startedAt) AS lastTrace, argMax(callSpan, startedAt) AS lastSpan
		FROM (%s)
		GROUP BY day, ServiceName, namespace, environment, agentName, entry
		ORDER BY day
		LIMIT %d`, calls, maxGenAIDailyRows)
	return q, append([]any{tz}, callArgs...)
}

// DailyUsage 每天每个用途的调用次数与 token（按调用聚合后再按天汇总，与 ListCalls 同一个调用口径）；
// Day 是那个时区里的日期（以 UTC 零点的时刻表示）
func (r *genaiRepository) DailyUsage(ctx context.Context, opts repository.GenAIQueryOptions) ([]apm.GenAIDailyUsage, error) {
	q, args := buildGenAIDailyQuery(opts)
	rows, err := r.client.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查大模型每天的用量: %w", err)
	}
	defer rows.Close()
	out := []apm.GenAIDailyUsage{}
	for rows.Next() {
		var d apm.GenAIDailyUsage
		var calls uint64
		var last apm.GenAILastCall
		if err := rows.Scan(&d.Day, &d.Service, &d.Namespace, &d.Environment, &d.Agent, &d.EntrySpan, &calls, &d.Tokens, &last.At, &last.TraceID, &last.SpanID); err != nil {
			return nil, fmt.Errorf("读大模型每天的用量: %w", err)
		}
		d.Calls, d.Last = int(calls), &last
		d.Day = d.Day.UTC()
		out = append(out, d)
	}
	return out, rows.Err()
}
