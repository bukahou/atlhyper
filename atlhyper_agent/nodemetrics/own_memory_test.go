package nodemetrics

import (
	"context"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"go.opentelemetry.io/collector/pdata/pmetric"

	"AtlHyper/atlhyper_agent/nodemetrics/readset"
	"AtlHyper/model_v3/metrics"
)

// readOnce 照一种读法读一次，读到的是 text
func readOnce(t *testing.T, read readset.Set, text string) pmetric.Metrics {
	t.Helper()
	c := &Config{Job: "node-exporter", Read: read}
	source := prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) { return parsed(t, text), nil })
	out, err := (&node{config: c, writer: c.writer(testVersion), reader: newReader(source)}).scrape(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func named(md pmetric.Metrics, name string) (found []pmetric.Metric) {
	for _, resource := range md.ResourceMetrics().All() {
		for _, scope := range resource.ScopeMetrics().All() {
			for _, m := range scope.Metrics().All() {
				if m.Name() == name {
					found = append(found, m)
				}
			}
		}
	}
	return found
}

// 外面的机器多送一条：Agent 自己用着多少内存。集群里的节点、另一份读脚本的都不送
func TestOwnMemory_OnlyFromMachinesOutside(t *testing.T) {
	const load = "# TYPE node_load1 gauge\nnode_load1 0.5\n"
	sent := readOnce(t, readset.Machine, load)
	own := named(sent, metrics.MetricAgentMemory)
	if len(own) != 1 || own[0].Type() != pmetric.MetricTypeGauge || own[0].Gauge().DataPoints().Len() != 1 {
		t.Fatalf("送了 %d 条", len(own))
	}
	point, at := own[0].Gauge().DataPoints().At(0), named(sent, "node_load1")[0].Gauge().DataPoints().At(0).Timestamp()
	if v := point.DoubleValue(); v < 1<<20 || v > 4<<30 || point.Attributes().Len() != 0 || point.Timestamp() != at {
		t.Errorf("%v 字节，标签 %v，时刻 %v（别的是 %v）", v, point.Attributes().AsRaw(), point.Timestamp(), at)
	}
	for _, read := range []readset.Set{readset.Node, readset.Scripts} {
		if got := named(readOnce(t, read, load), metrics.MetricAgentMemory); len(got) != 0 {
			t.Errorf("读法 %q 也送了", read)
		}
	}
}

// 机器的一样都没有读到时不单送它：不然看着像读到了，刚更新的一版会被当成好的
func TestOwnMemory_IsNotAReading(t *testing.T) {
	before := machineRead.Swap(false)
	defer machineRead.Store(before)
	if n := readOnce(t, readset.Machine, "").DataPointCount(); n != 0 || MachineRead() {
		t.Errorf("什么都没读到，送了 %d 条；当成读到了：%v", n, MachineRead())
	}
}

func BenchmarkOwnMemory(b *testing.B) {
	for b.Loop() {
		ownMemory()
	}
}
