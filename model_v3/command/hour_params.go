// hour_params.go 按整点小时算统计（hour_stats 子动作）的参数：要哪几份、哪几段时间。

package command

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
	logmodel "AtlHyper/model_v3/log"
)

// 按小时的统计：长的时间范围由已经过去的小时合出来，Agent 只查没有存下的那几段
const (
	TraceHourStats = "hour_stats"
	LogsHourStats  = "hour_stats"
)

const (
	// MaxHourRanges 一次最多几段
	MaxHourRanges = 8
	// MaxHourStatsSpan 一次合计最多多长：要聚合的几份每一段都要读明细，执行方自己守着这个上限
	MaxHourStatsSpan = 12 * time.Hour
	// MaxHourCountsSpan 只数个数时合计最多多长（只读时间一列）
	MaxHourCountsSpan = 31 * 24 * time.Hour
)

// HourRange 一段 [From, To)，RFC 3339
type HourRange struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// HourStatsParams hour_stats 的参数
type HourStatsParams struct {
	// Parts 要哪几份（链路 apm.HourPart*，日志 logmodel.HourPart*，机器与网址 history.Part*）
	Parts  []string    `json:"parts,omitempty"`
	Ranges []HourRange `json:"ranges,omitempty"`
	// Background 没有人在等：让有人在等的查询先拿 ClickHouse 的空位，并少用几个核
	Background bool `json:"background,omitempty"`
}

var (
	traceHourParts = setOf(apm.HourPartServices, apm.HourPartOperations, apm.HourPartCalls, apm.HourPartCounts)
	logHourParts   = setOf(logmodel.HourPartLevels, logmodel.HourPartCounts)
	// metricHourParts 机器与网址的（query_metrics）
	metricHourParts = setOf(history.PartMachines, history.PartSites, history.PartMachineCounts, history.PartSiteCounts)
)

func (p HourStatsParams) given() bool { return len(p.Parts) > 0 || len(p.Ranges) > 0 || p.Background }

// validate countsParts 是只数个数的那几份：只要它们时可以看得更长
func (p HourStatsParams) validate(known map[string]bool, countsParts ...string) error {
	if len(p.Parts) == 0 {
		return errors.New("hour_stats 须给出 parts")
	}
	for _, part := range p.Parts {
		if !known[part] {
			return fmt.Errorf("未知的 parts: %q", part)
		}
	}
	if len(p.Ranges) == 0 || len(p.Ranges) > MaxHourRanges {
		return fmt.Errorf("ranges 须有 1–%d 段，收到 %d", MaxHourRanges, len(p.Ranges))
	}
	var span time.Duration
	for _, r := range p.Ranges {
		if !r.From.Before(r.To) {
			return errors.New("ranges 的 from 须早于 to")
		}
		span += r.To.Sub(r.From)
	}
	limit := MaxHourStatsSpan
	if !slices.ContainsFunc(p.Parts, func(part string) bool { return !slices.Contains(countsParts, part) }) {
		limit = MaxHourCountsSpan
	}
	if span > limit {
		return fmt.Errorf("ranges 合计最多 %s，收到 %s", limit, span)
	}
	return nil
}
