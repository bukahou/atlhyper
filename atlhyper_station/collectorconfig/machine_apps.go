package collectorconfig

import (
	"AtlHyper/atlhyper_agent_v2/service/machineintake"
)

// 外面的机器上的应用送来的链路、指标、日志：壳整理过（appshape）才交到这个只听本机的口，服务归在 K8s 里不可能有的命名空间下面，
// 所以与集群里的写进同一批表，各处按服务查的照样查得到。⛔ 不经认 Pod 的那几步：连过来的是壳自己，会全记到 Station 头上。

const (
	receiverMachineApps = "otlp/machine_apps"

	exporterMachineApps       = "clickhouse/machine_apps"
	exporterMachineAppMetrics = "clickhouse/machine_app_metrics"
)

// 等着写库的最多几批、几路写。另排一队：外面的应用狂打，也不占集群自己的链路、日志、指标的
const (
	machineAppBatches   = 40
	machineAppConsumers = 2
)

func addMachineApps(c *config, p StationParams) {
	receiver := machineReceiver{}
	receiver.Protocols.HTTP = machineListen{Endpoint: machineintake.AppsAddress}
	c.Receivers[receiverMachineApps] = receiver
	queue := QueueParams{Size: machineAppBatches, Consumers: machineAppConsumers}
	c.Exporters[exporterMachineApps] = storeEvents(p.ClickHouse, queue)
	c.Exporters[exporterMachineAppMetrics] = storeMetrics(p.ClickHouse, queue)
	from := func(exporter string, processors ...string) pipeline {
		return pipeline{Receivers: []string{receiverMachineApps}, Processors: append([]string{processorMemory, processorUnwritable}, processors...), Exporters: []string{exporter}}
	}
	c.Service.Pipelines["traces/machine_apps"] = from(exporterMachineApps, processorResource, processorHealthSpans)
	c.Service.Pipelines["logs/machine_apps"] = from(exporterMachineApps, processorResource)
	c.Service.Pipelines["metrics/machine_apps"] = from(exporterMachineAppMetrics, processorResource)
}
