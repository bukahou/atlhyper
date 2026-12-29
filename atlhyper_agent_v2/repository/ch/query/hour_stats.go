// hour_stats.go 按整点小时算链路与日志的统计：结果可以相加，主控存下已经过去的小时，长的时间范围由它们合出来。
//
// 分组键、失败的认法、耗时分布的算法都与现查的几条查询同一套表达式。改了它们要给 apm.HourStatsScheme /
// log.HourStatsScheme 加一（守卫：hour_stats_scheme_test.go），否则主控会把新旧两种取法加在一起。

package query

import (
	"context"
	"fmt"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/log"
)

const (
	// maxHourRows 一条查询最多几行（组数 × 小时数）；到了就标 Truncated，主控不拿这份来合
	maxHourRows = 20000
	// hourParentSlack 认调用方时，父段的时间范围往前多看多久：跨服务的父段是发出调用的那一段，与子段几乎同时开始
	hourParentSlack = 10 * time.Minute
	// hourClockSkew 往后多看多久：两台机器的时钟差
	hourClockSkew = time.Minute
	// hourParallelParts 有人在等时几份一起查；没人等时一份一份来
	hourParallelParts = 3
	// backgroundSettings 没人在等的查询少用几个核，页面的查询不必等它让出来
	backgroundSettings = "\n\t\tSETTINGS max_threads = 2"
)

type hourStatsRepository struct {
	client sdk.ClickHouseClient
}

// NewHourStatsRepository 创建按小时统计的查询仓库
func NewHourStatsRepository(client sdk.ClickHouseClient) repository.HourStatsRepository {
	return &hourStatsRepository{client: client}
}

// hourWindow 要查的几段时间，换成条件与参数
func hourWindow(ranges []command.HourRange, before, after time.Duration) (string, []any) {
	rs := make([]timeRange, len(ranges))
	for i, r := range ranges {
		rs[i] = timeRange{r.From.UTC().Add(-before), r.To.UTC()}
	}
	return spanRangesCond(rs, after)
}

// requestStatsScan requestStatsCols 的扫描目标
type requestStatsScan struct {
	stats   apm.RequestStats
	buckets []uint16
	counts  []uint64
	// estimated 估计一共几个；与收到的一样多时不带
	estimated float64
}

func (s *requestStatsScan) dest() []any {
	return []any{&s.stats.Count, &s.stats.Errors, &s.stats.SumNs, &s.stats.MinNs, &s.stats.MaxNs, &s.buckets, &s.counts, &s.estimated}
}

func (s *requestStatsScan) read() (apm.RequestStats, error) {
	encoded, err := apm.EncodeLatencyCounts(s.buckets, s.counts)
	s.stats.Latency = encoded
	if apm.WeightOf(s.stats.Count, s.estimated) > 0 {
		s.stats.Estimated = apm.RoundTo(s.estimated, 1)
	}
	return s.stats, err
}

// TraceHours 链路的几份统计。个数先数：之后几份读到的只会不少于它，主控据此认得出后来又到的段
func (r *hourStatsRepository) TraceHours(ctx context.Context, q repository.HourStatsQuery) (*apm.HourStats, error) {
	out := &apm.HourStats{Scheme: apm.HourStatsScheme}
	where, args := hourWindow(q.Ranges, 0, 0)
	if slices.Contains(q.Parts, apm.HourPartCounts) {
		counts, err := r.hourCounts(ctx, q, "otel_traces", where, args)
		if err != nil {
			return nil, err
		}
		for hour, n := range counts {
			out.Counts = append(out.Counts, apm.HourCount{Hour: hour, Count: n})
		}
		slices.SortFunc(out.Counts, func(a, b apm.HourCount) int { return int(a.Hour - b.Hour) })
	}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallelParts(q))
	var cut [4]bool
	if slices.Contains(q.Parts, apm.HourPartServices) {
		g.Go(func() (err error) {
			out.Services, cut[0], err = scanHours(gctx, r, q, hourServicesSQL(where), args, scanHourService)
			return err
		})
	}
	if slices.Contains(q.Parts, apm.HourPartOperations) {
		g.Go(func() (err error) {
			out.Operations, cut[1], err = scanHours(gctx, r, q, hourOperationsSQL(where), args, scanHourOperation)
			return err
		})
	}
	if slices.Contains(q.Parts, apm.HourPartCalls) {
		g.Go(func() (err error) {
			parents, parentArgs := hourWindow(q.Ranges, hourParentSlack, hourClockSkew)
			out.Edges, cut[2], err = scanHours(gctx, r, q, hourEdgesSQL(where, parents), append(slices.Clone(args), parentArgs...), scanHourEdge)
			return err
		})
		g.Go(func() (err error) {
			out.Clients, cut[3], err = scanHours(gctx, r, q, hourClientsSQL(where), args, scanHourClient)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	out.Truncated = slices.Contains(cut[:], true)
	return out, nil
}

func parallelParts(q repository.HourStatsQuery) int {
	if q.Background {
		return 1
	}
	return hourParallelParts
}

// hourCounts 每个整点一共多少行
func (r *hourStatsRepository) hourCounts(ctx context.Context, q repository.HourStatsQuery, table, where string, args []any) (map[int64]int64, error) {
	type hourCount struct{ hour, n int64 }
	rows, _, err := scanHours(ctx, r, q, hourCountsSQL(table, where), args, func(scan func(...any) error) (hourCount, error) {
		var at time.Time
		var n int64
		err := scan(&at, &n)
		return hourCount{at.Unix(), n}, err
	})
	out := make(map[int64]int64, len(rows))
	for _, c := range rows {
		out[c.hour] = c.n
	}
	return out, err
}

// scanHours 跑一条按小时的查询。读不了的行直接算这次失败：少一行就是少算，合出来的数会悄悄变小
func scanHours[T any](ctx context.Context, r *hourStatsRepository, q repository.HourStatsQuery, query string, args []any, one func(scan func(...any) error) (T, error)) ([]T, bool, error) {
	if q.Background {
		query += backgroundSettings
	}
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("按小时统计: %w", err)
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		row, err := one(rows.Scan)
		if err != nil {
			return nil, false, fmt.Errorf("读按小时的统计: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("按小时统计: %w", err)
	}
	return out, len(out) >= maxHourRows, nil
}

func scanHourService(scan func(...any) error) (s apm.HourService, err error) {
	var at, latest, slow time.Time
	var st requestStatsScan
	dest := append([]any{&at, &s.Name, &s.Namespace, &s.Environment}, st.dest()...)
	if err = scan(append(dest, &s.Workload, &s.K8sNamespace, &s.WorkloadRef, &s.Pod, &latest, &slow)...); err != nil {
		return s, err
	}
	s.Hour, s.LatestNs = at.Unix(), latest.UnixNano()
	if slow.Unix() > 0 { // 一个慢请求都没有时 maxIf 给的是 1970-01-01
		s.LatestSlowNs = slow.UnixNano()
	}
	s.RequestStats, err = st.read()
	return s, err
}

func scanHourOperation(scan func(...any) error) (o apm.HourOperation, err error) {
	var at time.Time
	var st requestStatsScan
	if err = scan(append([]any{&at, &o.Service, &o.Namespace, &o.Environment, &o.Operation}, st.dest()...)...); err != nil {
		return o, err
	}
	o.Hour = at.Unix()
	o.RequestStats, err = st.read()
	return o, err
}

func scanHourEdge(scan func(...any) error) (e apm.HourEdge, err error) {
	var at time.Time
	var st requestStatsScan
	dest := []any{&at, &e.SourceNamespace, &e.Source, &e.SourceEnvironment, &e.TargetNamespace, &e.Target, &e.TargetEnvironment}
	if err = scan(append(dest, st.dest()...)...); err != nil {
		return e, err
	}
	e.Hour = at.Unix()
	e.RequestStats, err = st.read()
	return e, err
}

func scanHourClient(scan func(...any) error) (c apm.HourClientCall, err error) {
	var at time.Time
	var st requestStatsScan
	dest := []any{&at, &c.Service, &c.Namespace, &c.Environment, &c.K8sNamespace, &c.DBSystem, &c.DBName, &c.PeerService, &c.PeerHost, &c.PeerPort}
	if err = scan(append(append(dest, st.dest()...), &c.ErrorSpans)...); err != nil {
		return c, err
	}
	c.Hour = at.Unix()
	c.RequestStats, err = st.read()
	return c, err
}

// LogHours 日志的几份统计
func (r *hourStatsRepository) LogHours(ctx context.Context, q repository.HourStatsQuery) (*log.HourStats, error) {
	out := &log.HourStats{Scheme: log.HourStatsScheme}
	where, args := hourWindow(q.Ranges, 0, 0)
	if slices.Contains(q.Parts, log.HourPartCounts) {
		counts, err := r.hourCounts(ctx, q, "otel_logs", where, args)
		if err != nil {
			return nil, err
		}
		for hour, n := range counts {
			out.Counts = append(out.Counts, log.HourLogCount{Hour: hour, Count: n})
		}
		slices.SortFunc(out.Counts, func(a, b log.HourLogCount) int { return int(a.Hour - b.Hour) })
	}
	if !slices.Contains(q.Parts, log.HourPartLevels) {
		return out, nil
	}
	var err error
	out.Levels, out.Truncated, err = scanHours(ctx, r, q, hourLogLevelsSQL(where), args, func(scan func(...any) error) (l log.HourLogs, err error) {
		var at time.Time
		err = scan(&at, &l.Service, &l.Namespace, &l.Environment, &l.Severity, &l.Count)
		l.Hour = at.Unix()
		return l, err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
