package nodemetrics

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"
	"go.opentelemetry.io/collector/pdata/pmetric"

	"AtlHyper/atlhyper_agent/nodemetrics/programs"
	"AtlHyper/atlhyper_agent/nodemetrics/readset"
	"AtlHyper/model_v3/metrics"
)

// 名字、类型照约定；资源属性与机器的指标一样，Station 才认得出是同一台
func TestWritePrograms(t *testing.T) {
	c := &Config{Job: "node-exporter", NodeName: "node-1", Read: readset.Node}
	at := time.Date(2030, 1, 1, 0, 1, 0, 0, time.UTC)
	row := []programs.Row{{Key: metrics.ProgramKey{Unit: "cron.service", Program: "backup.py"}, Kind: metrics.ProgramTimer, Value: 5}}
	out := c.writer(testVersion).writePrograms([]programs.Reading{
		{Metric: metrics.MetricProgramCPU, Since: at.Add(-15 * time.Second), Total: 0.5, Rows: row},
		{Metric: metrics.MetricProgramMemory, Total: 9, Rows: row},
		{Metric: metrics.MetricProgramDiskIO, Direction: metrics.DiskWrite, Since: at.Add(-time.Minute), Total: 7},
	}, at)
	other := c.writer(testVersion).write(nil, nil, at)
	if got, want := out.ResourceMetrics().At(0).Resource().Attributes(), other.ResourceMetrics().At(0).Resource().Attributes(); !got.Equal(want) {
		t.Errorf("资源属性 %v，机器的指标是 %v", got.AsRaw(), want.AsRaw())
	}
	cpu, memory, disk := named(out, metrics.MetricProgramCPU)[0], named(out, metrics.MetricProgramMemory)[0], named(out, metrics.MetricProgramDiskIO)[0]
	points := cpu.Gauge().DataPoints()
	if points.Len() != 2 || points.At(0).Attributes().Len() != 1 || points.At(0).DoubleValue() != 0.5 {
		t.Fatalf("第一条是整台的：%d %v", points.Len(), points.At(0).Attributes().AsRaw())
	}
	var keys []string
	for key := range points.At(1).Attributes().All() {
		keys = append(keys, key)
	}
	if strings.Join(keys, " ") != "atlhyper.program.kind process.executable.name systemd.unit.name" {
		t.Errorf("标签 %v", keys)
	}
	if memory.Sum().IsMonotonic() || memory.Sum().AggregationTemporality() != pmetric.AggregationTemporalityCumulative {
		t.Error("内存可增可减")
	}
	if !disk.Sum().IsMonotonic() || disk.Sum().AggregationTemporality() != pmetric.AggregationTemporalityDelta || disk.Sum().DataPoints().At(0).StartTimestamp() != stampOf(at.Add(-time.Minute)) {
		t.Error("读写是这一段的增量")
	}
	for _, name := range metrics.ProgramUsageMetrics() {
		if !slices.Contains(metrics.MachineMetrics(), name) {
			t.Errorf("Station 不收外面机器的 %s", name)
		}
	}
}

func TestReadsPrograms(t *testing.T) {
	for read, want := range map[readset.Set]bool{readset.Node: true, readset.Machine: true, readset.Scripts: false} {
		if got := (&Config{Read: read}).readsPrograms(); got != want {
			t.Errorf("%s：%v", read, got)
		}
	}
}

func TestNoteMacWhole(t *testing.T) {
	t.Cleanup(func() { macWhole.Store(nil) })
	noteMacWhole(parsed(t, "# TYPE node_load1 gauge\nnode_load1 1\n"))
	if macWhole.Load() != nil {
		t.Error("没有读到处理器与内存，不当成零")
	}
	noteMacWhole(parsed(t, `# TYPE node_cpu_seconds_total counter
node_cpu_seconds_total{cpu="0",mode="idle"} 900
node_cpu_seconds_total{cpu="0",mode="user"} 50
node_cpu_seconds_total{cpu="1",mode="system"} 25
# TYPE node_memory_MemAvailable_bytes gauge
node_memory_MemAvailable_bytes 600
# TYPE node_memory_MemTotal_bytes gauge
node_memory_MemTotal_bytes 1000
`))
	if got, want := *macWhole.Load(), (programs.MacWhole{Busy: 75, Cores: 2, Memory: 400}); got != want {
		t.Errorf("%+v，要 %+v", got, want)
	}
}

// 关着的一样都不读：读的部件没有打开，连它要的目录都不看；隔一分钟说一声
func TestProgramUsage_Off(t *testing.T) {
	c := &Config{Job: "node", Read: readset.Machine, SkipPrograms: true, Paths: Paths{Proc: "/nonexistent/proc", Sys: "/nonexistent/sys", Root: "/"}}
	var said bytes.Buffer
	p := &programUsage{config: c, writer: c.writer(testVersion), log: slog.New(slog.NewTextHandler(&said, nil))}
	if err := p.start(t.Context(), nil); err != nil || p.reader != nil || said.Len() > 0 {
		t.Fatalf("关着时不该去打开：%v %q", err, said.String())
	}
	out, err := p.scrape(t.Context())
	if err != nil || out.MetricCount() != 1 || out.DataPointCount() != 1 {
		t.Fatalf("只说一声：%d %v", out.DataPointCount(), err)
	}
	if off := named(out, metrics.MetricProgramsOff); len(off) != 1 || off[0].Gauge().DataPoints().At(0).DoubleValue() != 1 {
		t.Errorf("%v", off)
	}
	at := p.saidAt
	for after, want := range map[time.Duration]int{15 * time.Second: 0, 45 * time.Second: 0, 59900 * time.Millisecond: 1} {
		if p.saidAt = at; p.sayOff(at.Add(after)).DataPointCount() != want {
			t.Errorf("过了 %s：要 %d 个点", after, want)
		}
	}
}

func TestNoteTimers_ServicesTheyStart(t *testing.T) {
	t.Cleanup(func() { timed.Store(nil) })
	noteTimers([]*dto.MetricFamily{parsed(t, "# TYPE node_systemd_timer_last_trigger_seconds gauge\nnode_systemd_timer_last_trigger_seconds{name=\"backup.timer\"} 1\n")[0]})
	if got := timedServices(); !got["backup.service"] || len(got) != 1 {
		t.Errorf("%v", got)
	}
}
