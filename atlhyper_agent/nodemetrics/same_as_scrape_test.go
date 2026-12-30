package nodemetrics

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/open-telemetry/opentelemetry-collector-contrib/receiver/prometheusreceiver"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/receiver/receivertest"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_agent/nodemetrics/readset"
	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

var thisMachine = Paths{Proc: "/proc", Sys: "/sys", Root: "/"}

const testNode = "node-1"

// awkward 样子特别的几条：几种类型、空的标签、与抓取加的标签同名的、要丢掉的网卡与空设备、我们不用的指标
const awkward = `# HELP node_uname_info Labeled system information as provided by the uname system call.
# TYPE node_uname_info gauge
node_uname_info{domainname="",machine="x86_64",nodename="real-name",release="6.8.0",sysname="Linux",version="#1"} 1
# HELP node_network_receive_bytes_total Network device statistic receive_bytes.
# TYPE node_network_receive_bytes_total counter
node_network_receive_bytes_total{device="enp5s0"} 1.234567890123e+12
node_network_receive_bytes_total{device="lxc0a1b2c"} 5
node_network_receive_bytes_total{device="lo"} 6
node_network_receive_bytes_total{device="wlo1"} 7
# HELP node_disk_read_bytes_total The total number of bytes read successfully.
# TYPE node_disk_read_bytes_total counter
node_disk_read_bytes_total{device="nbd0"} 1
node_disk_read_bytes_total{device="nvme0n1"} 2
# HELP node_filesystem_size_bytes Filesystem size in bytes.
# TYPE node_filesystem_size_bytes gauge
node_filesystem_size_bytes{device="/dev/root",device_error="",fstype="ext4",mountpoint="/"} 8
node_filesystem_size_bytes{device="/dev/nbd0",device_error="",fstype="ext4",mountpoint="/data"} 9
# HELP node_vmstat_pgfault /proc/vmstat information field pgfault.
# TYPE node_vmstat_pgfault untyped
node_vmstat_pgfault 42
# HELP node_disk_info Info of /sys/block/<block_device>.
# TYPE node_disk_info gauge
node_disk_info{device="nvme0n1"} 1
# HELP node_os_info A metric with a constant '1' value.
# TYPE node_os_info gauge
node_os_info{id="ubuntu",id_like="debian",pretty_name="Ubuntu 26.04 LTS",variant=""} 1
# HELP go_goroutines Number of goroutines that currently exist.
# TYPE go_goroutines gauge
go_goroutines 9
`

func parsed(t *testing.T, text string) []*dto.MetricFamily {
	t.Helper()
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return slices.Collect(maps.Values(families))
}

// ownToScrape 抓取自己附带的几个：没有查询用节点的这几个，自己读时不送
var ownToScrape = []string{"up", "scrape_duration_seconds", "scrape_samples_scraped", "scrape_samples_post_metric_relabeling", "scrape_series_added"}

// scraped 让官方的 prometheus 接收器按生成好的配置里第几份抓取去抓这一份，回它交出来的；render 给出配置，address 是去哪抓
func scraped(t *testing.T, families []*dto.MetricFamily, job int, render func(address string) ([]byte, error)) pmetric.Metrics {
	t.Helper()
	server := httptest.NewServer(promhttp.HandlerFor(prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
		ordered := slices.Clone(families)
		slices.SortFunc(ordered, func(a, b *dto.MetricFamily) int { return strings.Compare(a.GetName(), b.GetName()) })
		return ordered, nil
	}), promhttp.HandlerOpts{}))
	t.Cleanup(server.Close)

	content, err := render(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := confmap.NewRetrievedFromYAML(content)
	if err != nil {
		t.Fatal(err)
	}
	conf, err := source.AsConf()
	if err != nil {
		t.Fatal(err)
	}
	section, err := conf.Sub("receivers::prometheus")
	if err != nil {
		t.Fatal(err)
	}
	factory := prometheusreceiver.NewFactory()
	cfg := factory.CreateDefaultConfig()
	if err := section.Unmarshal(cfg); err != nil {
		t.Fatal(err)
	}
	jobs := &cfg.(*prometheusreceiver.Config).PrometheusConfig.ScrapeConfigs
	*jobs = (*jobs)[job : job+1]
	(*jobs)[0].ScrapeInterval, (*jobs)[0].ScrapeTimeout = model.Duration(time.Second), model.Duration(time.Second) // 15 秒一次太久
	got := &consumertest.MetricsSink{}
	settings := receivertest.NewNopSettings(factory.Type())
	receiver, err := factory.CreateMetrics(t.Context(), settings, cfg, got)
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.Start(t.Context(), componenttest.NewNopHost()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = receiver.Shutdown(context.Background()) }()
	for deadline := time.Now().Add(20 * time.Second); len(got.AllMetrics()) == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("20 秒没有抓到")
		}
	}
	return got.AllMetrics()[0]
}

// inCluster 集群里的节点抓已有的 node_exporter 的那份配置
func inCluster(address string) ([]byte, error) {
	return collectorconfig.Render(collectorconfig.AgentParams{
		NodeName: testNode, NodeExporter: collectorconfig.NodeExporterParams{Address: address},
		Pod:        collectorconfig.PodParams{Name: "agent-1", Namespace: "atlhyper", UID: "u1"},
		StationURL: "http://station.example.com:4318", Buffer: time.Minute, Memory: collectorconfig.MemoryParams{LimitMiB: 150, SpikeLimitMiB: 30},
		HealthAddress: "127.0.0.1:19133", MetricsAddress: "127.0.0.1:19888",
	})
}

const testRootDevice = "/dev/sda1"

// onOldMachines 早先装在外面的机器上的那份配置；从环境变量取的几样替上
func onOldMachines(address string) ([]byte, error) {
	content, err := machineconfig.RenderOfficial(machine.Plan{Logs: machine.LogsOff}, machineconfig.OfficialPart{})
	content = bytes.ReplaceAll(content, []byte("127.0.0.1:${env:NODE_EXPORTER_PORT}"), []byte(address))
	return bytes.ReplaceAll(content, []byte("${env:ROOT_DEVICE}"), []byte(testRootDevice)), err
}

// inOrder 属性连同先后：库里 Map 的先后不同就算另一条序列
func inOrder(attrs pcommon.Map) string {
	var out strings.Builder
	for key, value := range attrs.All() {
		fmt.Fprintf(&out, "%s=%q ", key, value.AsString())
	}
	return out.String()
}

// flat 每个数据点一行，除了时刻全写上
func flat(t *testing.T, md pmetric.Metrics) (lines []string) {
	t.Helper()
	for _, resource := range md.ResourceMetrics().All() {
		for _, group := range resource.ScopeMetrics().All() {
			for _, m := range group.Metrics().All() {
				if slices.Contains(ownToScrape, m.Name()) {
					continue
				}
				var points pmetric.NumberDataPointSlice
				kind := m.Type().String()
				switch m.Type() {
				case pmetric.MetricTypeGauge:
					points = m.Gauge().DataPoints()
				case pmetric.MetricTypeSum:
					points = m.Sum().DataPoints()
					kind += fmt.Sprint(m.Sum().AggregationTemporality(), m.Sum().IsMonotonic())
				default:
					t.Fatalf("%s 是 %s，节点的指标里不该有", m.Name(), kind)
				}
				for _, p := range points.All() {
					lines = append(lines, fmt.Sprintf("%s | %s %s | %s %q %q | 起点 %d 标记 %v %s | %s = %v", inOrder(resource.Resource().Attributes()),
						group.Scope().Name(), group.Scope().Version(), kind, m.Unit(), m.Description(), p.StartTimestamp(), p.Flags(), p.ValueType(), m.Name()+"{"+inOrder(p.Attributes())+"}", p.DoubleValue()))
				}
			}
		}
	}
	slices.Sort(lines)
	return lines
}

var testVersion = receivertest.NewNopSettings(receiverType).BuildInfo.Version

// onlyService 外面的机器写在资源上的，Station 一样都不留（collectorconfig 的 addMachines）：只核对是哪一份抓取的
func onlyService(md pmetric.Metrics) pmetric.Metrics {
	for _, resource := range md.ResourceMetrics().All() {
		resource.Resource().Attributes().RemoveIf(func(key string, _ pcommon.Value) bool { return key != "service.name" })
	}
	return md
}

func same(t *testing.T, scraped, written pmetric.Metrics) {
	t.Helper()
	want, got := flat(t, scraped), flat(t, written)
	if len(want) == 0 {
		t.Fatal("没有抓到任何一条：这里什么都没有对")
	}
	for _, line := range want {
		if !slices.Contains(got, line) {
			t.Errorf("少了：%s", line)
		}
	}
	for _, line := range got {
		if !slices.Contains(want, line) {
			t.Errorf("多了：%s", line)
		}
	}
	t.Logf("对了 %d 条", len(want))
}

// scriptReadings 外面的机器上另开的两项给出来的样子
const scriptReadings = `# HELP node_systemd_unit_state Systemd unit
# TYPE node_systemd_unit_state gauge
node_systemd_unit_state{name="backup.service",state="active",type="oneshot"} 0
node_systemd_unit_state{name="backup.service",state="failed",type="oneshot"} 1
node_systemd_unit_state{name="backup.timer",state="active",type=""} 1
# HELP node_systemd_timer_last_trigger_seconds Seconds since epoch of last trigger.
# TYPE node_systemd_timer_last_trigger_seconds gauge
node_systemd_timer_last_trigger_seconds{name="backup.timer"} 1.7670528e+09
# HELP node_systemd_units Summary of systemd unit states
# TYPE node_systemd_units gauge
node_systemd_units{state="active"} 200
# HELP atlhyper_script_run_exit_code Metric read from /var/lib/atlhyper-machine-runs/root/a.prom
# TYPE atlhyper_script_run_exit_code gauge
atlhyper_script_run_exit_code{script="backup",user="root",instance="x"} 3
# HELP atlhyper_script_started_timestamp_seconds Metric read from /var/lib/atlhyper-machine-runs/root/a.prom
# TYPE atlhyper_script_started_timestamp_seconds untyped
atlhyper_script_started_timestamp_seconds{script="backup",user="root"} 1.767052812e+09
# HELP node_textfile_mtime_seconds Unixtime mtime of textfiles successfully read.
# TYPE node_textfile_mtime_seconds gauge
node_textfile_mtime_seconds{file="a.prom"} 1.7e+09
`

// 同一份读数，自己写成的与官方的 prometheus 接收器抓来的逐条一样：资源属性、标签与先后、类型、单位、说明、数值
func TestWrite_SameAsScraped(t *testing.T) {
	source, err := openNode(&Config{Paths: thisMachine}, logger.Module("test").Slog())
	if err != nil {
		t.Fatal(err)
	}
	real, err := source.Gather()
	if err != nil {
		t.Logf("这台机器有几项没读成：%v", err)
	}
	for name, families := range map[string][]*dto.MetricFamily{"样子特别的": parsed(t, awkward), "这台机器": real} {
		t.Run(name, func(t *testing.T) {
			same(t, scraped(t, families, 0, inCluster), (&Config{Job: "node-exporter", NodeName: testNode}).writer(testVersion).write(families, nil, time.Now()))
		})
		t.Run("外面的机器："+name, func(t *testing.T) {
			w := (&Config{Job: "node-exporter", Read: readset.Machine}).writer(testVersion)
			w.rootDevice = testRootDevice
			same(t, onlyService(scraped(t, families, 0, onOldMachines)), w.write(families, nil, time.Now()))
		})
	}
	t.Run("外面的机器：脚本", func(t *testing.T) {
		families := parsed(t, scriptReadings)
		same(t, onlyService(scraped(t, families, 1, onOldMachines)), (&Config{Job: "scripts", Read: readset.Scripts}).writer(testVersion).write(families, nil, time.Now()))
	})
	// 平常的 Linux 上一定有的几个：真的读到了东西
	names := map[string]bool{}
	for _, family := range real {
		names[family.GetName()] = wantedMetric(family.GetName())
	}
	for _, name := range []string{"node_load1", "node_cpu_seconds_total", "node_memory_MemAvailable_bytes", "node_filesystem_avail_bytes", "node_network_receive_bytes_total", "node_uname_info", "node_boot_time_seconds"} {
		if !names[name] {
			t.Errorf("这台机器没有读到 %s", name)
		}
	}
}

func wantedMetric(name string) bool { return slices.Contains(metrics.NodeExporterMetrics, name) }
