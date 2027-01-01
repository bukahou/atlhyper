package baseline

import "AtlHyper/atlhyper_master/shared/aiops"

// OnlyUnavailable 这个信号只说明「没有可用的副本」（没在运行、没就绪、正在被删除），不说明为什么：
// 停旧起新的发布期间必然会有。崩溃、内存超限、镜像拉不下来、重启次数、资源、错误率、延迟都不算
func OnlyUnavailable(metric, reason string) bool {
	switch metric {
	case "is_running", "not_ready_containers", "deployment_impact":
		return true
	case "container_anomaly":
		return reason == "NotReady" || reason == aiops.ReasonPodTerminating
	}
	return false
}
