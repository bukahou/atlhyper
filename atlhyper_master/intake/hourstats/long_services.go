// long_services.go 一个服务更长的历史：存着的各格合成曲线与整段的统计；它在哪一格还没出现、哪一格只是没有请求。

package hourstats

import (
	"context"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
)

// serviceQuery 看哪个集群的哪个服务
type serviceQuery struct {
	clusterID, service string
	scope              apm.ServiceScope
}

// rows 一格里属于它的各行（一个命名空间、一个环境一行）
func (q serviceQuery) rows(c *periodCell) (out []*history.ServiceDay) {
	for i := range c.stats.Services {
		if d := &c.stats.Services[i]; d.Name == q.service && q.scope.Matches(d.Namespace, d.Environment) {
			out = append(out, d)
		}
	}
	return out
}

func (q serviceQuery) in(cells []periodCell) bool {
	return slices.ContainsFunc(cells, func(c periodCell) bool { return len(q.rows(&c)) > 0 })
}

// ServiceHistory 见 service.QueryHistory
func (s *Service) ServiceHistory(ctx context.Context, clusterID, service string, scope apm.ServiceScope, from, to time.Time) (*model.ServiceHistory, error) {
	now, q := s.now(), serviceQuery{clusterID, service, scope}
	g := gridOf(from, to, now)
	cells, err := s.cells(ctx, clusterID, apm.HourPartServices, g)
	if err != nil {
		return nil, err
	}
	first := slices.IndexFunc(cells, func(c periodCell) bool { return len(q.rows(&c)) > 0 })
	if first != 0 { // 头几格没有它：以前就有的是那几格没有请求，以前没有的是还没出现
		before, err := s.seenBefore(ctx, q, g.from)
		if err != nil {
			return nil, err
		}
		switch {
		case before:
			first = 0
		case first < 0:
			after, err := s.seenInDays(ctx, q, g.to.Truncate(dayStep), now)
			if err != nil || !after {
				return nil, err
			}
			first = len(cells)
		}
	}
	out := &model.ServiceHistory{Service: service, Start: g.from, End: g.end(now), HistorySpan: s.historySpan(clusterID, apm.HourPartServices, g), Points: []model.ServiceHistoryPoint{}}
	var whole totals
	namespaces := map[string]bool{}
	for i := first; i < len(cells); i++ {
		p, err := q.point(&cells[i], g, &whole, namespaces)
		if err != nil {
			return nil, err
		}
		out.Points = append(out.Points, p)
	}
	out.Total = requestStatsOf(&whole)
	if out.Namespace = scope.Namespace; out.Namespace == "" && len(namespaces) == 1 {
		for only := range namespaces {
			out.Namespace = only
		}
	}
	return out, nil
}

// point 一格合成一个点，并加进整段的统计
func (q serviceQuery) point(c *periodCell, g grid, whole *totals, namespaces map[string]bool) (p model.ServiceHistoryPoint, err error) {
	var sum totals
	rows := q.rows(c)
	for _, d := range rows {
		namespaces[d.Namespace] = true
		if err := sum.add(d.RequestStats); err != nil {
			return p, err
		}
		if err := whole.add(d.RequestStats); err != nil {
			return p, err
		}
	}
	p = model.ServiceHistoryPoint{Timestamp: time.Unix(c.at, 0).UTC(), RPS: apm.RoundRPS(sum.estimated / (float64(c.hours) * 3600)), ServiceRequestStats: requestStatsOf(&sum)}
	if g.step == time.Hour {
		return p, nil
	}
	if c.hours < 24 {
		p.Hours = c.hours
	}
	if len(rows) == 1 {
		d := rows[0]
		p.PerHour = &model.RequestsPerHour{Fewest: d.FewestRequests, Most: d.MostRequests}
		if d.SlowestHour > 0 {
			p.SlowestHour = &model.SlowestHour{At: time.Unix(d.SlowestHour, 0).UTC(), P95Ms: d.SlowestP95Ms, Requests: d.SlowestRequests}
		}
	}
	return p, nil
}

// requestStatsOf 数的算法与现查时同一套（见 totals）；一个请求都没有时没有成功率与延迟，⛔ 不给 0
func requestStatsOf(t *totals) model.ServiceRequestStats {
	if t.count == 0 {
		return model.ServiceRequestStats{}
	}
	success, avg, p50, p95, p99 := apm.RoundTo(t.successRate(), 4), apm.RoundTo(t.avgMs(), 2), t.pctMs(0.5), t.pctMs(0.95), t.pctMs(0.99)
	return model.ServiceRequestStats{Requests: int64(math.Round(t.estimated)), ErrorCount: apm.Estimated(t.errors, t.weight()),
		SuccessRate: &success, AvgMs: &avg, P50Ms: &p50, P95Ms: &p95, P99Ms: &p99}
}

// seenBefore 这个服务在这一刻之前存过没有
func (s *Service) seenBefore(ctx context.Context, q serviceQuery, at time.Time) (bool, error) {
	midnight := at.Truncate(dayStep)
	if midnight.Before(at) { // 当天这一刻之后的不算
		cells, err := s.hourCells(ctx, q.clusterID, apm.HourPartServices, grid{midnight, at, time.Hour})
		if err != nil || q.in(cells) {
			return err == nil, err
		}
	}
	first := s.dataFrom(q.clusterID, apm.HourPartServices)
	if first == nil {
		return false, nil
	}
	return s.seenInDays(ctx, q, first.Truncate(dayStep), midnight)
}

// seenInDays 从 from 那天起、到 to 为止存过它没有：从近的往远找，一次读一个月
func (s *Service) seenInDays(ctx context.Context, q serviceQuery, from, to time.Time) (bool, error) {
	const month = 30 * dayStep
	for to.After(from) {
		start := to.Truncate(dayStep).Add(-month)
		if start.Before(from) {
			start = from
		}
		cells, err := s.cells(ctx, q.clusterID, apm.HourPartServices, grid{start, to, dayStep})
		if err != nil || q.in(cells) {
			return err == nil, err
		}
		to = start
	}
	return false, nil
}

// barelyLater 差这么多以内不算晚：看「7 天」时 ClickHouse 正好清掉头上的一两个小时
const barelyLater = 3 * time.Hour

// OperationsFrom 见 query.LongHistoryReader。接口、调用跟着 ClickHouse 走，过期就没有；服务的留得更久
func (s *Service) OperationsFrom(clusterID string, from time.Time) *time.Time {
	services, operations := s.dataFrom(clusterID, apm.HourPartServices), s.dataFrom(clusterID, apm.HourPartOperations)
	if services == nil || operations == nil {
		return nil
	}
	if later := operations.Add(-barelyLater); !services.Before(later) || !from.Before(later) {
		return nil
	}
	return operations
}
