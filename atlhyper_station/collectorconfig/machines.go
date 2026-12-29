package collectorconfig

import (
	"strings"

	"AtlHyper/atlhyper_agent_v2/service/machineintake"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// 不在 K8s 里的机器送来的指标：经主控、由壳交到这个只听本机的口（machineintake），自成一条管道，不与集群里的混。
//
// 是哪台机器只看壳带来的请求头（主控按令牌认的）。数据自己写的资源属性全部不要：里面可以自称是集群里的某台节点、某个 Pod。
// 指标只留节点指标那一份清单：别的名字（如入口的请求数）会被当成集群自己的。

const (
	receiverMachines      = "otlp/machines"
	processorMachineOnly  = "filter/machines"
	processorDropClaims   = "transform/machines"
	processorMachineStamp = "resource/machines"
)

type machineReceiver struct {
	Protocols struct {
		HTTP machineListen `json:"http"`
	} `json:"protocols"`
}

type machineListen struct {
	Endpoint string `json:"endpoint"`
	// IncludeMetadata 请求头跟着数据往下走，写属性的那一步才读得到
	IncludeMetadata bool `json:"include_metadata"`
}

func addMachines(c *config) {
	receiver := machineReceiver{}
	receiver.Protocols.HTTP = machineListen{Endpoint: machineintake.CollectorAddress, IncludeMetadata: true}
	c.Receivers[receiverMachines] = receiver
	c.Processors[processorMachineOnly] = metricFilter{ErrorMode: ignoreErrors, Conditions: []string{
		`not IsMatch(metric.name, "^(` + strings.Join(metrics.MachineMetrics(), "|") + `)$")`,
		// 时钟快得离谱的机器：存下来的话，这些点会一直是「最新的」
		`datapoint.time > Now() + Duration("10m")`,
	}}
	c.Processors[processorDropClaims] = transform{ErrorMode: ignoreErrors, Metrics: []statementsGroup{
		{Context: "resource", Statements: []string{`keep_keys(attributes, [])`}},
		{Context: "datapoint", Statements: []string{
			`delete_matching_keys(attributes, "^k8s\\.")`,
			// 名字、标签都是机器上写的，可以是任何东西：太长的截掉，太多的不要
			`truncate_all(attributes, 256)`, `limit(attributes, 16, [])`,
		}},
	}}
	c.Processors[processorMachineStamp] = resourceProcessor{Attributes: []attributeAction{
		{Key: "service.name", Value: machine.ServiceName, Action: "upsert"},
		{Key: "net.host.name", FromContext: fromHeader(machineintake.HeaderHost), Action: "upsert"}, // 查询按它认是哪台，与节点同一列
		{Key: "host.name", FromContext: fromHeader(machineintake.HeaderName), Action: "upsert"},
		{Key: "host.id", FromContext: fromHeader(machineintake.HeaderID), Action: "upsert"},
	}}
	c.Service.Pipelines["metrics/machines"] = pipeline{
		Receivers:  []string{receiverMachines},
		Processors: []string{processorMemory, processorUnwritable, processorMachineOnly, processorDropClaims, processorMachineStamp, processorResource},
		Exporters:  []string{exporterClickHouseMetrics},
	}
}

func fromHeader(name string) string { return "metadata." + name }
