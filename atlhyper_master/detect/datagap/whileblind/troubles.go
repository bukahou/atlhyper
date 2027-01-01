// Package whileblind 监控数据断着的那一段里，哪几个服务坏过又好了：数据补进来之后回头看一次，写在「监控数据又有了」那一条里。
//
// 怎么算坏过与持续变差的检测同一条线（detect/aiops/sustained）：前几天这个时候、断之前的几个小时都没有这么差。
// 断之前就坏着的、现在还没好的不在这里说：它们各有自己的事件。
//
// 查 ClickHouse：先看断着的那一段各服务的曲线（服务清单的迷你曲线用的同一条），隔一会儿再看，请求数不变了才算补齐；
// 补齐了再各查一次断之前、回来之后的几分钟。一次断线一共四次，平常一次都不查
package whileblind

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

const (
	// around 断之前、回来之后各看这么久：断之前就坏着的、回来还坏着的不算
	around = 3 * time.Minute
	// maxSpan 断了更久的只看最后这么久：格子太粗，说不出坏了多久
	maxSpan = 12 * time.Hour
	// shortest 坏的格子合起来至少这么久；minBad 至少这么多个失败的（慢的看这么多个请求）
	shortest = 5 * time.Minute
	minBad   = 10
	// fewest 一格里至少这么多个请求才看
	fewest = 5
)

// Reader 回头看
type Reader struct {
	apm   apmwindow.Querier
	hours aiops.ServiceHourReader
}

// NewReader apm 经 Station 查；hours 主控存着的按小时的统计
func NewReader(apm apmwindow.Querier, hours aiops.ServiceHourReader) *Reader {
	return &Reader{apm: apm, hours: hours}
}

// Seen 看一次的结果
type Seen struct {
	// Requests 断着的那一段里现在查得到多少个请求
	Requests int64
	// Settled 和上一次看到的一样多：补齐了，Troubles 作数
	Settled bool
	// Troubles 坏过又好了的，要紧的在前
	Troubles []aiops.MissedTrouble
}

// Look 数据从 from 断到 back（集群的钟）；before 上一次看到多少个请求，第一次为负
func (r *Reader) Look(ctx context.Context, clusterID string, from, back time.Time, before int64) (Seen, error) {
	from, back = from.UTC().Truncate(time.Minute), back.UTC().Truncate(time.Minute)
	from = later(from, back.Add(-maxSpan))
	if !back.After(from) {
		return Seen{Settled: true}, nil
	}
	all, _, err := apmwindow.Series(ctx, r.apm, clusterID, windowOf(from, back), 0, "", "", nil)
	if err != nil {
		return Seen{}, err
	}
	out, spells := Seen{}, map[string][]cell{}
	for i := range all {
		s := &all[i]
		cells := cellsOf(s, from, back)
		spells[aiops.ServiceKey(s.Namespace, s.ServiceName, s.Environment)] = cells
		for _, c := range cells {
			out.Requests += int64(c.n)
		}
	}
	if out.Settled = out.Requests == before; !out.Settled || out.Requests == 0 {
		return out, nil
	}
	first, err := r.cells(ctx, clusterID, from.Add(-around), from)
	if err != nil {
		return Seen{}, err
	}
	last, err := r.cells(ctx, clusterID, back, back.Add(around))
	if err != nil {
		return Seen{}, err
	}
	usual, found := sustained.NewUsualHours(clusterID, r.hours), []ranked{}
	for key, cells := range spells {
		if lines, ok := usual.Lines(key, from, back); ok {
			if one, ok := judge(cells, first[key], last[key], lines); ok {
				one.trouble.Subject = key
				found = append(found, one)
			}
		}
	}
	slices.SortFunc(found, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(kindOrder[a.trouble.Kind], kindOrder[b.trouble.Kind]), -cmp.Compare(a.share, b.share), cmp.Compare(a.trouble.Subject, b.trouble.Subject))
	})
	for _, one := range found {
		out.Troubles = append(out.Troubles, one.trouble)
	}
	return out, nil
}

func windowOf(from, to time.Time) command.TimeWindow {
	return command.TimeWindow{StartTime: from.Format(time.RFC3339), EndTime: to.Format(time.RFC3339)}
}

// cells 各服务在这几分钟里合起来的
func (r *Reader) cells(ctx context.Context, clusterID string, from, to time.Time) (map[string]cell, error) {
	rows, err := apmwindow.Services(ctx, r.apm, clusterID, windowOf(from, to), 0)
	if err != nil {
		return nil, err
	}
	out := make(map[string]cell, len(rows))
	for _, s := range rows {
		out[aiops.ServiceKey(s.Namespace, s.Name, s.Environment)] = cell{n: float64(s.SpanCount), errorRate: 1 - s.SuccessRate, p95: s.P95Ms, long: to.Sub(from)}
	}
	return out, nil
}

var kindOrder = map[aiops.Trouble]int{aiops.TroubleFailing: 0, aiops.TroubleSlow: 1}

type ranked struct {
	trouble aiops.MissedTrouble
	share   float64 // 坏的时候坏的占几成：源头那一个最高，跟着它坏的低一些
}

// cell 一格
type cell struct {
	n, errorRate, p95 float64       // n 是收到的个数
	long              time.Duration // 有多久落在断着的那一段里
}

func cellsOf(series *cluster.APMServiceTimeSeries, from, back time.Time) (out []cell) {
	step := max(series.StepSeconds, 1)
	for _, p := range series.Points {
		end := p.Timestamp.Add(time.Duration(step) * time.Second)
		out = append(out, cell{n: math.Round(p.RPS * apm.BucketSeconds(p.Timestamp, step, from, back) / max(p.Weight, 1)), errorRate: 1 - p.SuccessRate, p95: p.P95Ms,
			long: earlier(end, back).Sub(later(p.Timestamp, from))})
	}
	return out
}

// judge 坏过又好了没有：失败的先说，没有失败的再看慢没慢。断之前就坏着、回来之后还坏着的不算；回来之后没有几个请求的说不出好没好，也不算
func judge(during []cell, before, after cell, lines sustained.Lines) (ranked, bool) {
	for _, one := range []struct {
		kind aiops.Trouble
		over func(cell) bool
		bad  func(cell) float64
	}{
		{aiops.TroubleFailing, func(c cell) bool { return c.errorRate >= lines.ErrorRate }, func(c cell) float64 { return c.n * c.errorRate }},
		{aiops.TroubleSlow, func(c cell) bool { return c.p95 >= lines.P95Ms }, func(c cell) float64 { return c.n }},
	} {
		is := func(c cell) bool { return c.n >= fewest && one.over(c) }
		if is(before) || is(after) || after.n < fewest {
			continue
		}
		long, bad, all := time.Duration(0), 0.0, 0.0
		for _, c := range during {
			if is(c) {
				long, bad, all = long+c.long, bad+one.bad(c), all+c.n
			}
		}
		if long >= shortest && bad >= minBad {
			return ranked{aiops.MissedTrouble{Kind: one.kind, Minutes: int(math.Round(long.Minutes()))}, bad / all}, true
		}
	}
	return ranked{}, false
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
