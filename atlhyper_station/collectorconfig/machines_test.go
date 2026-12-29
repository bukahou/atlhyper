package collectorconfig

import (
	"fmt"
	"maps"
	"net"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent_v2/service/machineintake"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// 一台机器自称是集群里的节点、Pod，还夹带别的指标：入库的只有它自己的节点指标，写着主控按令牌认的名字
func TestMachines_ClaimsAreIgnored(t *testing.T) {
	c := sampleParams().layout()
	headers := map[string]string{machineintake.HeaderHost: machine.HostID("backup-01"), machineintake.HeaderName: "backup-01", machineintake.HeaderID: "m1"}
	claims := map[string]string{
		"net.host.name": "node-1", "host.name": "node-1", "service.name": nodeExporterJob, "server.address": "node-1", "service.instance.id": "node-1",
		"k8s.node.name": "node-1", "k8s.pod.name": "checkout-0", "k8s.pod.uid": "00000000-0000-0000-0000-0000000000c0", "k8s.namespace.name": "shop", "cluster.name": "other",
	}
	got := runPipelineFrom(t, c, "metrics/machines", headers, []flowPoint{
		{name: "node_load1", resource: claims, attrs: map[string]string{"k8s.node.name": "node-1"}, connection: "checkout-0"},
		{name: "node_os_info", resource: claims, attrs: map[string]string{"pretty_name": "Ubuntu 24.04"}},
		{name: "ingress_requests_total", resource: claims, attrs: map[string]string{"service": "shop/checkout"}},
		{name: "node_load1_evil", resource: claims},
		{name: "node_load1", resource: claims, noValue: true},
	})
	if len(got) != 2 || got[0].name != "node_load1" || got[1].name != "node_os_info" {
		t.Fatalf("留下的 %+v", got)
	}
	want := map[string]string{"service.name": "machine", "net.host.name": "machine/backup-01", "host.name": "backup-01", "host.id": "m1",
		"cluster.name": "cluster-1", "k8s.cluster.name": "cluster-1"}
	for _, p := range got {
		if !maps.Equal(p.resource, want) {
			t.Errorf("%s 的资源属性 %v\n要 %v", p.name, p.resource, want)
		}
	}
	if len(got[0].attrs) != 0 || got[1].attrs["pretty_name"] != "Ubuntu 24.04" {
		t.Errorf("数据点上的属性 %v %v", got[0].attrs, got[1].attrs)
	}
}

// 脚本的几样收得进来；名字、标签写得再长再多，进库的都有上限
func TestMachines_ScriptMetrics(t *testing.T) {
	headers := map[string]string{machineintake.HeaderHost: machine.HostID("backup-01"), machineintake.HeaderName: "backup-01", machineintake.HeaderID: "m1"}
	many := map[string]string{"script": strings.Repeat("x", 5000)}
	for i := range 40 {
		many[fmt.Sprintf("y%02d", i)] = "1"
	}
	var points []flowPoint
	for _, name := range metrics.ScriptMetrics() {
		points = append(points, flowPoint{name: name, attrs: many})
	}
	got := runPipelineFrom(t, sampleParams().layout(), "metrics/machines", headers, append(points, flowPoint{name: "atlhyper_script_anything", attrs: many}))
	if len(got) != len(points) {
		t.Fatalf("留下 %d 样，要 %d 样", len(got), len(points))
	}
	for _, p := range got {
		if len(p.attrs) != 16 || len(p.attrs["script"]) != 256 {
			t.Errorf("%s 还有 %d 个标签，名字 %d 个字", p.name, len(p.attrs), len(p.attrs["script"]))
		}
	}
}

// 那个口只听本机，请求头要带得下去；不与应用送数据的口、别的管道混
func TestMachines_OwnReceiver(t *testing.T) {
	c := sampleParams().layout()
	receiver := c.Receivers[receiverMachines].(machineReceiver).Protocols.HTTP
	host, _, err := net.SplitHostPort(receiver.Endpoint)
	if err != nil || !net.ParseIP(host).IsLoopback() || !receiver.IncludeMetadata {
		t.Errorf("%+v", receiver)
	}
	for id, p := range c.Service.Pipelines {
		for _, r := range p.Receivers {
			if (r == receiverMachines) != (id == "metrics/machines") {
				t.Errorf("管道 %s 从 %s 收", id, r)
			}
		}
	}
}
