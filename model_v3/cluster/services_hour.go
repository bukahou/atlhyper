package cluster

import (
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/log"
)

// ServicesHour 一个整点小时里各服务的请求统计与各级别的日志条数（主控存着的）
type ServicesHour struct {
	Services []apm.HourService
	// LogsStored 日志的那一份也备好了；没备好时 Logs 为空，不能当成没有日志
	LogsStored bool
	Logs       []log.HourLogs
}
