// atlhyper_master_v2/gateway/handler/observe_apm_helpers.go
// APM 时序辅助函数（从 observe_timeline.go 拆分）
package observe

// sliceContains 检查字符串切片是否包含目标值
func sliceContains(ss []string, target string) bool {
	for _, s := range ss {
		if s == target {
			return true
		}
	}
	return false
}
