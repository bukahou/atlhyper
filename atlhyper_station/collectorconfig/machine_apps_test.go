package collectorconfig

import (
	"net"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent_v2/service/machineintake"
)

// 外面的应用：自己的口、自己的队，写进与集群同一批表；不认 Pod，也不与机器自己的混
func TestMachineApps_OwnReceiverAndQueue(t *testing.T) {
	c := sampleParams().layout()
	receiver := c.Receivers[receiverMachineApps].(machineReceiver).Protocols.HTTP
	host, _, err := net.SplitHostPort(receiver.Endpoint)
	if err != nil || !net.ParseIP(host).IsLoopback() || receiver.Endpoint == machineintake.CollectorAddress {
		t.Errorf("口 %q", receiver.Endpoint)
	}
	exporters := map[string]string{"traces/machine_apps": exporterMachineApps, "logs/machine_apps": exporterMachineApps, "metrics/machine_apps": exporterMachineAppMetrics}
	for id, p := range c.Service.Pipelines {
		want, own := exporters[id]
		if slices.Contains(p.Receivers, receiverMachineApps) != own || own && len(p.Receivers) != 1 {
			t.Errorf("管道 %s 从 %v 收", id, p.Receivers)
		}
		if !own {
			for _, e := range p.Exporters {
				if e == exporterMachineApps || e == exporterMachineAppMetrics {
					t.Errorf("%s 也走应用的那一队", id)
				}
			}
			continue
		}
		if !slices.Equal(p.Exporters, []string{want}) {
			t.Errorf("%s 写到 %v", id, p.Exporters)
		}
		for _, step := range p.Processors {
			if step == processorPodInfo || strings.Contains(step, "instance") {
				t.Errorf("%s 过了 %s：会认成 Station 的 Pod", id, step)
			}
		}
	}
	for own, cluster := range map[string]string{exporterMachineApps: exporterClickHouse, exporterMachineAppMetrics: exporterClickHouseMetrics} {
		a, b := c.Exporters[own].(clickhouseExporter), c.Exporters[cluster].(clickhouseExporter)
		if a.TracesTable != b.TracesTable || a.LogsTable != b.LogsTable || a.MetricsTable != b.MetricsTable || a.Queue.Size == 0 {
			t.Errorf("%s 与集群的写在不同的表里，或没有队：%+v", own, a)
		}
	}
	if steps := c.Service.Pipelines["traces/machine_apps"].Processors; !slices.Contains(steps, processorHealthSpans) {
		t.Errorf("健康检查没有去掉：%v", steps)
	}
}
