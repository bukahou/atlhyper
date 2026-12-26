// collector_intake_catalog.go 采集器自己报的几个数：收不下、写不进库的有多少，等着写的排了多长。采集与查询两端的对齐点。
//
// 名字是 OpenTelemetry Collector 自己定的（官方文档 Internal telemetry），照原样入库，不改名。
// 采集端：atlhyper_station/collectorconfig（station_self.go），Station 的采集器每分钟抓一次自己；查询端：collector_intake.go。
package query

import "AtlHyper/model_v3/cluster"

// 采集器给每种信号的那一份各起一个名字
var intakeSignalSuffixes = []struct{ signal, suffix string }{
	{cluster.IntakeTraces, "spans"},
	{cluster.IntakeLogs, "log_records"},
	{cluster.IntakeMetrics, "metric_points"},
}

const (
	// collectorLostPrefix 收下了、一直没能写出去、最后丢掉的
	collectorLostPrefix = "otelcol_exporter_send_failed_"
	// collectorRefusedPrefix 没收下、退回发送方的：内存或队列满了。发送方重发一次就再数一次
	collectorRefusedPrefix = "otelcol_receiver_refused_"

	collectorQueueSize     = "otelcol_exporter_queue_size"
	collectorQueueCapacity = "otelcol_exporter_queue_capacity"
)

// CollectorIntakeMetrics 全部要的，抓取只留它们
func CollectorIntakeMetrics() (names []string) {
	for _, prefix := range []string{collectorLostPrefix, collectorRefusedPrefix} {
		for _, s := range intakeSignalSuffixes {
			names = append(names, prefix+s.suffix)
		}
	}
	return append(names, collectorQueueSize, collectorQueueCapacity)
}
