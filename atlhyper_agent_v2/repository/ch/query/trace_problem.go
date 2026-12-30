package query

import (
	"context"
	"strings"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// ListProblemTraces 只要有问题的链路，慢的在前：出错的（服务端的错先列，调用方的问题在后），或有服务处理得比它那条线（p.SlowOver）还慢的
func (r *traceRepository) ListProblemTraces(ctx context.Context, p command.QueryTracesParams, limit int, since time.Duration) ([]apm.TraceSummary, error) {
	conds, args := traceTimeCondition("Timestamp", since, p.StartTime, p.EndTime)
	scopeCond, scopeArgs := scopeConds(apm.ServiceScope{Env: p.Env, EnvGroup: p.EnvGroup})
	conds, args = append(conds, scopeCond...), append(args, scopeArgs...)
	if p.MinDurationMs > 0 {
		conds = append(conds, "Duration >= ?")
		args = append(args, int64(p.MinDurationMs*1e6)) // ms → ns
	}
	orderBy := serverErrorsFirst
	if p.Problem == command.TraceProblemSlow {
		orderBy = "durationMs DESC"
		cond, condArgs := slowerThanLines(p.SlowOver)
		conds = append(conds, cond)
		args = append(args, condArgs...)
	} else {
		conds = append(conds, "StatusCode = "+apm.SQLStatusCodeError)
	}
	return r.scanTraceList(ctx, buildListTracesQuery(strings.Join(conds, " AND "), orderBy, limit), args)
}

// slowerThanLines 某个服务收到请求的那一段比它那条线还慢。先按最低的那条线筛：绝大多数段到这里就不用再认服务了
func slowerThanLines(lines []command.TraceSlowLine) (string, []any) {
	lowest := lines[0].Ms
	for _, l := range lines {
		lowest = min(lowest, l.Ms)
	}
	args := []any{int64(lowest * 1e6)}
	each := make([]string, 0, len(lines))
	for _, l := range lines {
		svc, svcArgs := serviceCond(l.Service, apm.ServiceScope{Namespace: l.Namespace, Env: &l.Env})
		each = append(each, "("+strings.Join(append(svc, "Duration >= ?"), " AND ")+")")
		args = append(append(args, svcArgs...), int64(l.Ms*1e6))
	}
	return "SpanKind = " + apm.SQLSpanKindServer + " AND Duration >= ? AND (" + strings.Join(each, " OR ") + ")", args
}
