// Package log 定义日志搜索数据模型
//
// 数据源: ClickHouse otel_logs 表
package log

import "time"

// Entry 单条日志记录
type Entry struct {
	Timestamp   time.Time         `json:"timestamp"`
	TraceId     string            `json:"traceId"`
	SpanId      string            `json:"spanId"`
	Severity    string            `json:"severity"`
	SeverityNum int32             `json:"severityNum"`
	ServiceName string            `json:"serviceName"`
	Body        string            `json:"body"`
	ScopeName   string            `json:"scopeName"`
	Attributes  map[string]string `json:"attributes"`
	Resource    map[string]string `json:"resource"`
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
}

// HistogramPoint 一个桶里各级别的条数
type HistogramPoint struct {
	Timestamp time.Time `json:"timestamp"`
	LevelCounts
}

// LevelCounts 按级别分组的条数：ERROR / SEVERE 算 error，WARN / WARNING 算 warn，INFO 算 info，其余（DEBUG 等）算 other
type LevelCounts struct {
	Error int64 `json:"error"`
	Warn  int64 `json:"warn"`
	Info  int64 `json:"info"`
	Other int64 `json:"other"`
}

// Add 把一个级别的条数加进来
func (c *LevelCounts) Add(severity string, n int64) {
	switch severity {
	case "ERROR", "SEVERE":
		c.Error += n
	case "WARN", "WARNING":
		c.Warn += n
	case "INFO":
		c.Info += n
	default:
		c.Other += n
	}
}
