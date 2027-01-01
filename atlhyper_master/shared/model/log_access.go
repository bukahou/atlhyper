package model

import "AtlHyper/model_v3/command"

// LogKindFor 读日志正文（或按关键词数条数）时要哪一类日志：容器日志的正文与直接看 Pod 日志同一项权限（pod.logs.read），
// 没有这项权限的只查应用日志。要哪一类只在这里定，⛔ 不在查出来之后再删（条数与翻页会不对）
func LogKindFor(canReadPodLogs bool) string {
	if canReadPodLogs {
		return command.LogKindAll
	}
	return command.LogKindApp
}
