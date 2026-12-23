package template

import "AtlHyper/atlhyper_master_v2/notifier/alert"

// telemetryBlindText 监控数据断着的时候哪些看不到、哪些照常
const telemetryBlindText = "服务的错误率、延迟、请求量和错误日志，网站从外面打不打得开，节点的磁盘：这些变坏了不会提醒。" +
	"Pod、节点、任务的状态照常在看；已经开着的事件停在原样，不会写成已恢复"

// telemetryFirstLook 先去看哪里，按怎么断的
func telemetryFirstLook(gap string) string {
	if gap == alert.TelemetryGapQueryFailed {
		return "存监控数据的 ClickHouse 在不在跑、磁盘满没满，再看 Agent 连不连得上它"
	}
	return "采集器（OTel Collector）是不是停了，再看它往 ClickHouse 写有没有报错"
}
