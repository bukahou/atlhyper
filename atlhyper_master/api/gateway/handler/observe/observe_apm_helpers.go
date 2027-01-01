// atlhyper_master_v2/gateway/handler/observe_apm_helpers.go
// APM 时序辅助函数（从 observe_timeline.go 拆分）
package observe

import "AtlHyper/model_v3/apm"

// sliceContains 检查字符串切片是否包含目标值
func sliceContains(ss []string, target string) bool {
	for _, s := range ss {
		if s == target {
			return true
		}
	}
	return false
}

// sharesServiceName 快照这段时间里，所选范围以外还有没有同名的服务（别的命名空间或别的环境）：
// 有时快照的最近链路（只带服务名）分不开它们
func sharesServiceName(rows []apm.APMService, service string, scope apm.ServiceScope) bool {
	for _, a := range rows {
		if a.Name == service && !scope.Matches(a.Namespace, a.Environment) {
			return true
		}
	}
	return false
}

// traceList 链路列表：快照直读与经指令通道同一种形状
type traceList struct {
	Traces []apm.TraceSummary `json:"traces"`
	Total  int                `json:"total"`
}

type traceListResponse struct {
	Message string    `json:"message"`
	Data    traceList `json:"data"`
}
