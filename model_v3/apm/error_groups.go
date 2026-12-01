package apm

import "time"

// error_groups.go 错误合并（S4）的查询结果：Agent 按「服务 + 错误类型 + 出错的操作」分组计数，Master 据此算指纹与状态。
//
// 错误类型取 span 上异常事件的 exception.type；没有异常事件时为空串（仍按服务与操作分开）。
// ⛔ 不按错误信息的文字归并：信息里有编号、地址，按文字归并就得用正则改写信息。

// ErrorGroupKey 同一种错误
type ErrorGroupKey struct {
	Service   string `json:"service"`
	ErrorType string `json:"errorType"` // 空串 = 这些出错的 span 没有异常事件
	Operation string `json:"operation"` // 出错的 span 名
}

// ErrorSample 一次出错（样例）
type ErrorSample struct {
	TraceID    string    `json:"traceId"`
	SpanID     string    `json:"spanId"`
	Timestamp  time.Time `json:"timestamp"`
	DurationMs float64   `json:"durationMs"`
	Pod        string    `json:"pod"`
	// Message 异常事件的 exception.message；没有时取 span 的状态信息（原文，只用于显示）
	Message string `json:"message"`
	// Stacktrace 异常事件的 exception.stacktrace（原文）；没有为空串
	Stacktrace string `json:"stacktrace"`
}

// ErrorDimension 出错的 span 在某个维度上的分布（只在查单个分组时给）
type ErrorDimension struct {
	Field string `json:"field"` // ErrorDimPod / ErrorDimVersion / ErrorDimNode
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// 分布的维度
const (
	ErrorDimPod     = "pod"
	ErrorDimVersion = "version"
	ErrorDimNode    = "node"
)

// ErrorGroupStat 一种错误在窗口内的统计
type ErrorGroupStat struct {
	ErrorGroupKey
	Namespace string    `json:"namespace"`
	Count     int64     `json:"count"`
	Traces    int64     `json:"traces"` // 涉及的请求（不同的 TraceId）
	FirstAt   time.Time `json:"firstAt"`
	LastAt    time.Time `json:"lastAt"`
	// Buckets 按 StepSeconds 分桶的次数（从 ErrorGroupsResult.From 起）；不要曲线时为空
	Buckets []int64       `json:"buckets,omitempty"`
	Samples []ErrorSample `json:"samples"`
}

// ErrorGroupBaseline 过去几天「同一时段」的次数之和
type ErrorGroupBaseline struct {
	ErrorGroupKey
	Count int64 `json:"count"`
}

// ErrorGroupsResult query_traces / error_groups 的结果
type ErrorGroupsResult struct {
	From        time.Time        `json:"from"` // 已按 StepSeconds 向下取整
	To          time.Time        `json:"to"`
	StepSeconds int              `json:"stepSeconds"`
	Groups      []ErrorGroupStat `json:"groups"`
	// Truncated 分组超过上限时只给了次数最多的那些
	Truncated bool `json:"truncated"`
	// Baseline 过去 BaselineDays 天同一时段的次数（没要时为空）
	BaselineDays int                  `json:"baselineDays"`
	Baseline     []ErrorGroupBaseline `json:"baseline"`
	// ServiceRequests 各服务在窗口内的入口请求数（Server span 数），算影响的请求占比
	ServiceRequests map[string]int64 `json:"serviceRequests"`
	// Dimensions 只查单个分组时给：出错的 span 在 Pod / 版本 / 节点上的分布
	Dimensions []ErrorDimension `json:"dimensions"`
}
