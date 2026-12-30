// Package log 定义日志搜索数据模型
//
// 数据源: ClickHouse otel_logs 表
package log

import (
	"slices"
	"strings"
)

import "time"

// Entry 单条日志记录
type Entry struct {
	Timestamp   time.Time `json:"timestamp"`
	TraceId     string    `json:"traceId"`
	SpanId      string    `json:"spanId"`
	Severity    string    `json:"severity"`
	SeverityNum int32     `json:"severityNum"`
	// Level 级别类别（LevelOf：error / warn / info / other）；页面按它配色与显示级别名
	Level       string            `json:"level"`
	ServiceName string            `json:"serviceName"`
	Body        string            `json:"body"`
	ScopeName   string            `json:"scopeName"`
	Attributes  map[string]string `json:"attributes"`
	Resource    map[string]string `json:"resource"`
	// Request 这条说的是哪次请求（RequestOf）：主控给页面时填，Station 不带
	Request *Request `json:"request,omitempty"`
}

func (l *Entry) HasTrace() bool { return l.TraceId != "" }

// Facet 分面统计项
type Facet struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// Facets 所有分面
type Facets struct {
	Services   []Facet `json:"services"`
	Severities []Facet `json:"severities"`
	Scopes     []Facet `json:"scopes"`
}

// QueryResult 日志搜索结果
type QueryResult struct {
	Logs   []Entry `json:"logs"`
	Total  int64   `json:"total"`
	Facets Facets  `json:"facets"`
	// FacetsFailed 按服务、级别的分布这一次没查到：Facets 是空的，⛔ 不当成没有
	FacetsFailed bool `json:"facetsFailed,omitempty"`
	// ContainerLogs 见 HistogramResult.ContainerLogs
	ContainerLogs *int64 `json:"containerLogs,omitempty"`
}

// HistogramBucket 单个直方图桶（服务端预聚合）
type HistogramBucket struct {
	Timestamp time.Time `json:"timestamp"`
	Severity  string    `json:"severity"`
	Count     int64     `json:"count"`
}

// HistogramResult 直方图查询结果
type HistogramResult struct {
	Buckets    []HistogramBucket `json:"buckets"`
	IntervalMs int64             `json:"intervalMs"`
	// Points 每个桶一点，按级别分组（error / warn / info / other），时间从早到晚；直接画堆叠柱
	Points []HistogramPoint `json:"points"`
	// Total 与 Levels：这个时间窗里的总条数与各级别条数（与 Points 同一批数据）
	Total  int64       `json:"total"`
	Levels LevelCounts `json:"levels"`
	// Services / Namespaces 同一个时间窗、同样筛选条件下按（服务，环境）、按命名空间的条数（从多到少，各有条数上限）；
	// 旧版 Agent 不带，解出来是 nil
	Services   []ServiceEnvCount `json:"services"`
	Namespaces []NamespaceCount  `json:"namespaces"`
	// Environments 同一个时间窗、同样筛选条件下按环境的条数（没报环境的是空串一项）：日志页的环境选项；旧版 Agent 不带，解出来是 nil
	Environments []EnvironmentCount `json:"environments"`
	// ContainerLogs 只要应用日志（command.LogKindApp）时给：同一个时间窗、同样的筛选条件下另有几条容器日志没算进来。
	// 不按关键词数（按了就能逐个试出正文里有没有某个词）。没限定只要应用日志，或旧版 Agent 不认这一项时为 nil
	ContainerLogs *int64 `json:"containerLogs,omitempty"`
}

// EnvironmentCount 一个环境的日志条数（空串 = 没报环境）
type EnvironmentCount struct {
	Environment string `json:"environment"`
	Count       int64  `json:"count"`
}

// HistogramPoint 一个桶里各级别的条数
type HistogramPoint struct {
	Timestamp time.Time `json:"timestamp"`
	LevelCounts
}

// LevelCounts 按级别分组的条数：ERROR / SEVERE / FATAL / CRITICAL 算 error，WARN / WARNING 算 warn，INFO 算 info，其余（DEBUG 等）算 other
type LevelCounts struct {
	Error int64 `json:"error"`
	Warn  int64 `json:"warn"`
	Info  int64 `json:"info"`
	Other int64 `json:"other"`
}

// severityClasses 级别类别 → 属于它的 severity。「哪些级别算错误 / 警告」全项目只有这一份：
// Agent 的日志筛选、错误计数、链路证据的错误级日志，Master 证据里日志的配色、页面的级别类别都按它（大小写不论）
var severityClasses = map[string][]string{
	LevelError: {SeverityError, SeveritySevere, SeverityFatal, SeverityCritical},
	LevelWarn:  {SeverityWarn, SeverityWarning},
	LevelInfo:  {SeverityInfo},
}

// classOf severity（或类别名）属于哪个类别；不属于任何类别返回空串
func classOf(s string) string {
	if _, ok := severityClasses[strings.ToLower(s)]; ok {
		return strings.ToLower(s)
	}
	for class, members := range severityClasses {
		if slices.Contains(members, strings.ToUpper(s)) {
			return class
		}
	}
	return ""
}

// 级别类别（LevelOf 的取值）
const (
	LevelError = "error"
	LevelWarn  = "warn"
	LevelInfo  = "info"
	LevelOther = "other"
)

// LevelOf 一个 severity 属于哪个级别类别（按 severityClasses）；不属于任何类别为 LevelOther
func LevelOf(severity string) string {
	if class := classOf(severity); class != "" {
		return class
	}
	return LevelOther
}

// SeveritiesOf 一个级别（类别名如 error，或其中任一 severity 如 SEVERE）对应的全部 severity；不属于任何类别的原样返回
func SeveritiesOf(level string) []string {
	if class := classOf(level); class != "" {
		return append([]string(nil), severityClasses[class]...)
	}
	return []string{level}
}

// ClassifiedSeverities 归进错误 / 警告 / 信息三类的全部 severity（按类别名排好，筛「其他」时排除它们）
func ClassifiedSeverities() []string {
	var out []string
	for _, class := range []string{LevelError, LevelWarn, LevelInfo} {
		out = append(out, severityClasses[class]...)
	}
	return out
}

// Add 把一个级别的条数加进来（按 severityClasses 归类，其余算 other）
func (c *LevelCounts) Add(severity string, n int64) {
	switch classOf(severity) {
	case LevelError:
		c.Error += n
	case LevelWarn:
		c.Warn += n
	case LevelInfo:
		c.Info += n
	default:
		c.Other += n
	}
}
