// 按时间窗查链路统计：要哪些、失败时怎么说。总览的结论、服务页与可观测的处理函数都用。

package handler

import (
	"AtlHyper/atlhyper_master/intake/apmwindow"
)

// APMRequest 这一页要哪些：服务统计之外的 Parts；Series 查同一个时间窗的分桶曲线（Service 非空时只查这个服务的，
// Env 非 nil 时只查这个环境的）
type APMRequest struct {
	Parts              apmwindow.Parts
	Series             bool
	Service, Namespace string
	Env                *string
}

// WindowError 按时间窗查询失败：状态码、原因代码与一句说明（不含 Agent 原文）
type WindowError struct {
	Status  int
	Code    string
	Message string
}

func (e *WindowError) Error() string { return e.Message }
