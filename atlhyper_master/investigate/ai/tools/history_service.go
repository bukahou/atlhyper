package tools

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// beyondLive 要的这一段 ClickHouse 里已经没有（或不全）：由主控存着的回答。写法不对的留给原来的路报
func beyondLive(p queryServiceParams, now time.Time) bool {
	if p.Release != "" {
		return false
	}
	from, _, err := spanParams{p.TimeRange, p.Start, p.End}.span(now)
	return err == nil && (p.TimeRange != "" || p.Start != "") && from.Before(now.Add(-command.TelemetryRetention-time.Minute))
}

// serviceHistory 一个服务过去一段的请求数、失败、延迟
func serviceHistory(ctx context.Context, d Deps, clusterID string, p queryServiceParams, now time.Time) (string, error) {
	if d.History == nil {
		return "", errNotWired("更长的历史")
	}
	keep := spanText(command.TelemetryRetention)
	if p.Operation != "" {
		return "", fmt.Errorf("%w：各接口的统计只有最近 %s；更早的只有整个服务的，不填 operation 再查", toolkit.ErrInvalidParams, keep)
	}
	from, to, err := spanParams{p.TimeRange, p.Start, p.End}.span(now)
	if err != nil {
		return "", err
	}
	h, err := d.History.ServiceHistory(ctx, clusterID, p.Name, apm.ServiceScope{Namespace: p.Namespace, Env: envFilter(p.Environment)}, from, to)
	if err != nil {
		return "", fmt.Errorf("读 %s/%s 的历史失败: %w", p.Namespace, p.Name, err)
	}
	if h == nil || hiddenOf(ctx).HasNamespace(p.Namespace) {
		return "", fmt.Errorf("%w：存着的历史里没有服务 %s/%s（名字要写链路里的服务名）", toolkit.ErrInvalidParams, p.Namespace, p.Name)
	}
	out := historyFrame(from, to, h.HistorySpan)
	out["name"], out["namespace"], out["hasData"] = h.Service, p.Namespace, len(h.Points) > 0
	out["partsNote"] = "接口、谁调用它、它调用谁、单次请求与日志只有最近 " + keep + "，这里没有"
	if len(h.Points) == 0 {
		return marshal(out)
	}
	per, width := rowsPer(from, to)
	pointAt := func(p model.ServiceHistoryPoint) time.Time { return p.Timestamp }
	days := map[string]bool{}
	starts, byDay := grouped(h.Points, from, historyDay, pointAt)
	for _, at := range starts {
		days[at.Format(time.DateOnly)] = true
	}
	out["per"], out["daysWithoutData"], out["total"] = per, daysWithout(from, to, h.DataFrom, days), statsRow(h.Total)
	out["slowestDays"], out["mostErrorsDays"] = worstDays(starts, byDay)
	rows := []map[string]any{}
	starts, groups := grouped(h.Points, from, width, pointAt)
	for i, at := range starts {
		rows = append(rows, requestsRow(at, groups[i]))
	}
	out["rows"] = rows
	return marshal(out)
}

func statsRow(s model.ServiceRequestStats) map[string]any {
	out := map[string]any{"requests": s.Requests, "errors": s.ErrorCount}
	if s.Requests > 0 {
		out["errorPct"] = apm.RoundTo(float64(s.ErrorCount)/float64(s.Requests)*100, 2)
		out["p50Ms"], out["p95Ms"], out["p99Ms"] = s.P50Ms, s.P95Ms, s.P99Ms
	}
	return out
}

// requestsRow 一行：个数相加；分位数合不出来，几格的给最低与最高
func requestsRow(at time.Time, points []model.ServiceHistoryPoint) map[string]any {
	row := map[string]any{"from": at.Format(time.DateOnly)}
	var requests, errors int64
	var low, high *float64
	for _, p := range points {
		requests, errors = requests+p.Requests, errors+p.ErrorCount
		if v := p.P95Ms; v != nil {
			if low == nil || *v < *low {
				low = v
			}
			if high == nil || *v > *high {
				high = v
			}
		}
	}
	row["requests"], row["errors"] = requests, errors
	switch {
	case low == nil:
	case len(points) == 1:
		row["p95Ms"] = *low
	default:
		row["p95LowMs"], row["p95HighMs"] = *low, *high
	}
	return row
}

// worstDays 最慢的几天（P95）与出错最多的几天
func worstDays(starts []time.Time, byDay [][]model.ServiceHistoryPoint) (slowest, failing []map[string]any) {
	type day struct {
		row    map[string]any
		p95    float64
		errors int64
	}
	all := make([]day, 0, len(starts))
	for i, at := range starts {
		d := day{row: requestsRow(at, byDay[i])}
		d.row["day"] = d.row["from"]
		delete(d.row, "from")
		for _, p := range byDay[i] {
			d.errors += p.ErrorCount
			if p.P95Ms != nil {
				d.p95 = max(d.p95, *p.P95Ms)
			}
			if p.SlowestHour != nil {
				d.row["slowestHour"] = p.SlowestHour
			}
		}
		all = append(all, d)
	}
	pick := func(by func(d day) float64) []map[string]any {
		out := []map[string]any{}
		sorted := slices.SortedStableFunc(slices.Values(all), func(a, b day) int { return cmp.Compare(by(b), by(a)) })
		for _, d := range sorted[:min(topDays, len(sorted))] {
			if by(d) > 0 {
				out = append(out, d.row)
			}
		}
		return out
	}
	return pick(func(d day) float64 { return d.p95 }), pick(func(d day) float64 { return float64(d.errors) })
}
