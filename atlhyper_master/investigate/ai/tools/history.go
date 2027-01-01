package tools

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
)

// history.go 7 天以前的：主控存着的按小时、按天的统计（页面 90 天、1 年看的同一份），合成几十行再给模型

const (
	historyDay = 24 * time.Hour
	// maxDayRows 一天一行最多几行：再长就一周一行
	maxDayRows = 35
	// topDays 最高的几天各列几个
	topDays = 3
	// noDataNote 没有数怎么说
	noDataNote = "没有数的日子是不知道当时怎样（还没有装上、中间断过、机器关着），不等于没有问题"
)

// historyReach 工具说明：各能看多久
var historyReach = fmt.Sprintf("能看多久：最近 %s按请求、按分钟；更早的只有存着的——按小时的留 %s、按天的留 %s，是平均、最低、最高（请求是个数与 P95）；接口、日志、链路、出错的分组都只有 %s。"+
	"daysWithoutData 是没有数的天数，dataFrom 之前也没有：那是不知道，⛔ 不说成没有问题。",
	spanText(command.TelemetryRetention), spanText(history.KeepHours), spanText(history.KeepDays), spanText(command.TelemetryRetention))

// hostHistoryNote 节点与机器的工具说明：给了时间时是什么
var hostHistoryNote = fmt.Sprintf("给了 name 与 time_range（或 start / end）时是它过去的走势：whole 整段各项的平均、最低、最高，highestDays 最高的几天，rows 每天一行（长过 %d 天的每周一行）；", maxDayRows) + historyReach

// LongHistoryReader 主控存着的历史（service.Query 满足；页面 90 天、1 年调的同一个函数）
type LongHistoryReader interface {
	MachineHistory(ctx context.Context, clusterID, node string, from, to time.Time) (*model.NodeMetricsHistoryResponse, error)
	ServiceHistory(ctx context.Context, clusterID, service string, scope apm.ServiceScope, from, to time.Time) (*model.ServiceHistory, error)
}

// spanParams 看哪一段：最近多少天，或一段起止
type spanParams struct{ TimeRange, Start, End string }

func (p spanParams) empty() bool { return p == spanParams{} }

func (p spanParams) span(now time.Time) (from, to time.Time, err error) {
	if p.TimeRange != "" && (p.Start != "" || p.End != "") {
		return from, to, fmt.Errorf("%w：time_range 与 start / end 只给一种", toolkit.ErrInvalidParams)
	}
	if p.TimeRange == "" {
		return absoluteRangeWithin(p.Start, p.End, history.KeepDays, history.KeepDays+historyDay, now)
	}
	d, err := command.ParseSince(p.TimeRange)
	if err != nil {
		return from, to, fmt.Errorf("%w：%v", toolkit.ErrInvalidParams, err)
	}
	if d > history.KeepDays {
		return from, to, fmt.Errorf("%w：最长 %s", toolkit.ErrInvalidParams, spanText(history.KeepDays))
	}
	return now.UTC().Add(-d), now.UTC(), nil
}

// historyFrame 各种历史都有的几项
func historyFrame(from, to time.Time, of model.HistorySpan) map[string]any {
	out := map[string]any{"window": from.Format(time.RFC3339) + " 到 " + to.Format(time.RFC3339), "dataFrom": of.DataFrom, "note": noDataNote}
	return out
}

// rowsPer 几天一行：短的一天，长的一周（从这一段的第一天数起）
func rowsPer(from, to time.Time) (per string, width time.Duration) {
	if to.Sub(from) <= maxDayRows*historyDay {
		return "day", historyDay
	}
	return "week", 7 * historyDay
}

// daysWithout 有数以来（这一段里）没有数的天数
func daysWithout(from, to time.Time, dataFrom *time.Time, days map[string]bool) (n int) {
	if dataFrom == nil {
		return 0
	}
	if dataFrom.After(from) {
		from = *dataFrom
	}
	for at := from.Truncate(historyDay); at.Before(to.Truncate(historyDay)); at = at.Add(historyDay) { // 今天还没过完，不算
		if !days[at.Format(time.DateOnly)] {
			n++
		}
	}
	return n
}

// hostFigures 机器的各条：历史里的键、写给模型的名字、每一行里带不带
var hostFigures = []struct {
	key, name string
	inRows    bool
}{
	{"cpu", "cpuPct", true}, {"memory", "memoryPct", true}, {"disk", "rootDiskPct", true}, {"load", "load1", false}, {"temp", "cpuTempC", false},
	{"netRx", "netInBytesPerSec", false}, {"netTx", "netOutBytesPerSec", false}, {"diskRead", "diskReadBytesPerSec", false}, {"diskWrite", "diskWriteBytesPerSec", false},
}

type historyBand struct {
	Avg float64 `json:"avg"`
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// bandOf 几格合成一格：平均按各格有数的小时数加权
func bandOf(points []model.TimeSeriesPoint) historyBand {
	out, hours := historyBand{Min: math.Inf(1), Max: math.Inf(-1)}, 0.0
	for _, p := range points {
		h := float64(cmp.Or(p.Hours, 24))
		low, high := p.Value, p.Value
		if p.Min != nil && p.Max != nil {
			low, high = *p.Min, *p.Max
		}
		out.Avg, hours = out.Avg+p.Value*h, hours+h
		out.Min, out.Max = min(out.Min, low), max(out.Max, high)
	}
	return historyBand{Avg: apm.RoundTo(out.Avg/hours, 1), Min: apm.RoundTo(out.Min, 1), Max: apm.RoundTo(out.Max, 1)}
}

// grouped 按 width 一组分好，从早到晚；at 是一格的时刻
func grouped[T any](cells []T, from time.Time, width time.Duration, at func(T) time.Time) (starts []time.Time, groups [][]T) {
	first := from.UTC().Truncate(historyDay)
	for _, c := range cells {
		start := first.Add(at(c).Sub(first).Truncate(width))
		if n := len(starts); n == 0 || !starts[n-1].Equal(start) {
			starts, groups = append(starts, start), append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], c)
	}
	return starts, groups
}

func pointTime(p model.TimeSeriesPoint) time.Time {
	at, _ := time.Parse(time.RFC3339, p.Timestamp) // 主控自己写的
	return at
}

// hostHistory 一台机器过去一段的走势；node 是存着时的名字（外面的机器带前缀），name 是写给模型的
func hostHistory(ctx context.Context, d Deps, clusterID, node, name string, p spanParams, now time.Time) (string, error) {
	if d.History == nil {
		return "", errNotWired("更长的历史")
	}
	if name == "" {
		return "", fmt.Errorf("%w：看过去的走势要写是哪一台（name）", toolkit.ErrInvalidParams)
	}
	from, to, err := p.span(now)
	if err != nil {
		return "", err
	}
	h, err := d.History.MachineHistory(ctx, clusterID, node, from, to)
	if err != nil {
		return "", fmt.Errorf("读 %s 的历史失败: %w", name, err)
	}
	out := historyFrame(from, to, h.HistorySpan)
	out["name"] = name
	per, width := rowsPer(from, to)
	days, whole, highest := map[string]bool{}, map[string]historyBand{}, map[string]any{}
	rows := map[time.Time]map[string]any{}
	for _, f := range hostFigures {
		points := h.Data[f.key]
		if len(points) == 0 {
			continue
		}
		whole[f.name] = bandOf(points)
		starts, each := grouped(points, from, historyDay, pointTime)
		for _, at := range starts {
			days[at.Format(time.DateOnly)] = true
		}
		highest[f.name] = highestDays(starts, each)
		if !f.inRows {
			continue
		}
		starts, each = grouped(points, from, width, pointTime)
		for i, at := range starts {
			if rows[at] == nil {
				rows[at] = map[string]any{"from": at.Format(time.DateOnly)}
			}
			rows[at][f.name] = bandOf(each[i])
		}
	}
	if out["hasData"] = len(days) > 0; len(days) == 0 {
		out["note"] = noDataNote + "。这一段一格都没有；也看看名字对不对"
		return marshal(out)
	}
	out["per"], out["daysWithoutData"], out["whole"], out["highestDays"] = per, daysWithout(from, to, h.DataFrom, days), whole, highest
	out["rows"] = sortedRows(rows)
	return marshal(out)
}

func sortedRows(rows map[time.Time]map[string]any) []map[string]any {
	at := make([]time.Time, 0, len(rows))
	for t := range rows {
		at = append(at, t)
	}
	slices.SortFunc(at, time.Time.Compare)
	out := make([]map[string]any, len(at))
	for i, t := range at {
		out[i] = rows[t]
	}
	return out
}

// highestDays 最高的几天（按那天的最高）
func highestDays(starts []time.Time, each [][]model.TimeSeriesPoint) []map[string]any {
	order := make([]int, len(starts))
	bands := make([]historyBand, len(starts))
	for i := range starts {
		order[i], bands[i] = i, bandOf(each[i])
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(bands[b].Max, bands[a].Max) })
	out := []map[string]any{}
	for _, i := range order[:min(topDays, len(order))] {
		out = append(out, map[string]any{"day": starts[i].Format(time.DateOnly), "max": bands[i].Max, "avg": bands[i].Avg})
	}
	return out
}
