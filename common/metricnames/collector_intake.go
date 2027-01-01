// collector_intake.go 采集器自己报的几个数：收不下、写不进库的有多少，等着写的排了多长。采集与查询两端的对齐点。
//
// 名字是 OpenTelemetry Collector 自己定的（官方文档 Internal telemetry），照原样入库，不改名。
// 采集端：common/collectorconfig（station_self.go），Station 的采集器每分钟抓一次自己；查询端：atlhyper_station/repository/ch/query/check 的 collector_intake.go。

package metricnames

import "AtlHyper/model/cluster"

// IntakeSignalSuffixes 采集器给每种信号的那一份各起一个名字
var IntakeSignalSuffixes = []struct{ Signal, Suffix string }{
	{cluster.IntakeTraces, "spans"},
	{cluster.IntakeLogs, "log_records"},
	{cluster.IntakeMetrics, "metric_points"},
}

const (
	// CollectorLostPrefix 收下了、一直没能写出去、最后丢掉的
	CollectorLostPrefix = "otelcol_exporter_send_failed_"
	// CollectorRefusedPrefix 没收下、退回发送方的：内存或队列满了。发送方重发一次就再数一次
	CollectorRefusedPrefix = "otelcol_receiver_refused_"

	CollectorQueueSize     = "otelcol_exporter_queue_size"
	CollectorQueueCapacity = "otelcol_exporter_queue_capacity"
)

// CollectorIntakeMetrics 全部要的，抓取只留它们
func CollectorIntakeMetrics() (names []string) {
	for _, prefix := range []string{CollectorLostPrefix, CollectorRefusedPrefix} {
		for _, s := range IntakeSignalSuffixes {
			names = append(names, prefix+s.Suffix)
		}
	}
	return append(names, CollectorQueueSize, CollectorQueueCapacity)
}
