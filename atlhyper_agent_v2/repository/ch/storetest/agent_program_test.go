//go:build realstore

package storetest

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"

	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/model_v3/metrics"
)

// officialNodeExporter 以前每台节点上装的那一个：库里已有的数据是它的样子，自己读出来的要和它一样。⛔ 不跟着升
const officialNodeExporter = "quay.io/prometheus/node-exporter:v1.8.2"

// nodeMounts 与安装包里一样：节点的目录只读挂在 /host 下面，用节点的网络与进程号
var nodeMounts = []string{"--pid", "host", "-v", "/proc:/host/proc:ro", "-v", "/sys:/host/sys:ro", "-v", "/:/host/root:ro,rslave", "--read-only", "--cap-drop", "ALL"}

// startAgent 编出 Agent 这个程序，放在容器里、照安装包的权限跑，送到 url
func startAgent(t testing.TB, url string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil { // 容器里不是这个用户
		t.Fatal(err)
	}
	program := filepath.Join(dir, "atlhyper-agent")
	build := exec.Command("go", "build", "-tags", "remove_all_sd", "-o", program, "AtlHyper/cmd/atlhyper_agent")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("编 Agent：%v\n%s", err, out)
	}
	args := append(slices.Clone(nodeMounts), "--user", "10001:10001", "-v", program+":/atlhyper-agent:ro", "--entrypoint", "/atlhyper-agent")
	for name, value := range map[string]string{
		"NODE_NAME": nodeName, "POD_NAME": agentPod.Name, "POD_NAMESPACE": agentPod.Namespace, "POD_UID": agentPod.UID,
		"AGENT_NODE_PROC": "/host/proc", "AGENT_NODE_SYS": "/host/sys", "AGENT_NODE_ROOT": "/host/root", "AGENT_NODE_EXPORTER_CONTAINER": "agent",
		"AGENT_STATION_URL": url, "AGENT_BUFFER": "1m", "AGENT_COLLECTOR_MEMORY_LIMIT_MIB": "192", "AGENT_COLLECTOR_MEMORY_SPIKE_MIB": "38",
		"AGENT_COLLECTOR_HEALTH_ADDRESS": "127.0.0.1:19133", "AGENT_COLLECTOR_METRICS_ADDRESS": "127.0.0.1:19888",
	} {
		args = append(args, "-e", name+"="+value)
	}
	runContainer(t, "agent", append(args, officialNodeExporter)...) // 只借它的镜像当底：程序是静态编的，不用再拉一个
	waitFor(t, "Agent 没有起来", 60*time.Second, answers("http://127.0.0.1:19133/"))
}

var agentPod = collectorconfig.PodParams{Name: "agent-1", Namespace: "atlhyper", UID: "00000000-0000-0000-0000-000000000001"}

// receivedMetrics 假的 Station：最近收到的那一批，写成「每条序列一行，不写数值」
type receivedMetrics struct {
	mu   sync.Mutex
	last map[string]bool
}

func (r *receivedMetrics) series() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

func listenAsStation(t *testing.T) (url string, received *receivedMetrics) {
	t.Helper()
	received = &receivedMetrics{}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := gzip.NewReader(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		raw, err := io.ReadAll(body)
		request := pmetricotlp.NewExportRequest()
		if err == nil {
			err = request.UnmarshalProto(raw)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if series := nodeSeries(request.Metrics()); len(series) > 0 {
			received.mu.Lock()
			received.last = series
			received.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Shutdown(context.Background()) })
	return "http://" + listener.Addr().String(), received
}

func ordered(attrs pcommon.Map, except ...string) string {
	var out strings.Builder
	for key, value := range attrs.All() {
		if !slices.Contains(except, key) {
			fmt.Fprintf(&out, "%s=%q ", key, value.AsString())
		}
	}
	return out.String()
}

// nodeSeries 我们用到的每个指标的每条序列：资源属性、名字、类型、单位、说明、标签与它们的先后。
// 只有「由哪个容器给」不比：以前是 node-exporter，现在就是 Agent 自己
func nodeSeries(md pmetric.Metrics) map[string]bool {
	out := map[string]bool{}
	for _, resource := range md.ResourceMetrics().All() {
		for _, scope := range resource.ScopeMetrics().All() {
			for _, m := range scope.Metrics().All() {
				if !slices.Contains(metrics.NodeExporterMetrics, m.Name()) {
					continue
				}
				points, kind := m.Gauge().DataPoints, "当前值"
				if m.Type() == pmetric.MetricTypeSum {
					points, kind = m.Sum().DataPoints, fmt.Sprint("累计 ", m.Sum().AggregationTemporality(), m.Sum().IsMonotonic())
				}
				for _, p := range points().All() {
					if p.Flags().NoRecordedValue() { // 上一次有、这一次没有的，Station 收到就丢
						continue
					}
					out[fmt.Sprintf("%s{%s} %s 单位 %q 说明 %q 来自 %s %s 资源 %s", m.Name(), ordered(p.Attributes()), kind, m.Unit(), m.Description(),
						scope.Scope().Name(), scope.Scope().Version(), ordered(resource.Resource().Attributes(), "k8s.container.name"))] = true
				}
			}
		}
	}
	return out
}

// TestAgentReadsLikeOfficialNodeExporter 同一台机器上，以前的装法（官方 node-exporter 1.8.2 加官方采集器）与 Agent 自己读各一次：
// 我们用到的每个指标、每条序列都一样。数值不比，两次读的时刻不同
func TestAgentReadsLikeOfficialNodeExporter(t *testing.T) {
	image := chartImages(t)
	oldURL, before := listenAsStation(t)
	newURL, now := listenAsStation(t)

	const address = "127.0.0.1:19100"
	runContainer(t, "node-exporter", append(slices.Clone(nodeMounts), "--user", "65534:65534", officialNodeExporter,
		"--path.procfs=/host/proc", "--path.sysfs=/host/sys", "--path.rootfs=/host/root", "--web.listen-address="+address,
		`--collector.filesystem.mount-points-exclude=^/(dev|proc|sys|var/lib/docker/.+|var/lib/kubelet/.+)($|/)`,
		`--collector.filesystem.fs-types-exclude=^(autofs|binfmt_misc|bpf|cgroup2?|configfs|debugfs|devpts|devtmpfs|fusectl|hugetlbfs|iso9660|mqueue|nsfs|overlay|proc|procfs|pstore|rpc_pipefs|securityfs|selinuxfs|squashfs|sysfs|tracefs)$`)...)
	config, err := collectorconfig.Render(collectorconfig.AgentParams{
		NodeName: nodeName, NodeExporter: collectorconfig.NodeExporterParams{Address: address, Container: "node-exporter"}, Pod: agentPod,
		StationURL: oldURL, Buffer: time.Minute, Memory: collectorconfig.MemoryParams{LimitMiB: 150, SpikeLimitMiB: 30},
		HealthAddress: "127.0.0.1:19233", MetricsAddress: "127.0.0.1:19988",
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	startCollector(t, dir, "official", image.Station.Collector.Image, config)
	startAgent(t, newURL)

	// 机器自己会变（ARP 表里来一个去一个、临时挂上一个盘）：等到某一刻两边一样为止，一直不一样才算错
	var missing, extra []string
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		old, new := before.series(), now.series()
		if len(old) == 0 || len(new) == 0 {
			missing = []string{fmt.Sprintf("还没有都送来：以前的装法 %d 条，Agent %d 条", len(old), len(new))}
			continue
		}
		missing, extra = notIn(old, new), notIn(new, old)
		if len(missing) == 0 && len(extra) == 0 {
			names := map[string]bool{}
			for line := range old {
				name, _, _ := strings.Cut(line, "{")
				names[name] = true
			}
			if len(names) < 50 || !names["node_load1"] || !names["node_filesystem_avail_bytes"] {
				t.Errorf("只对了 %d 个指标：%q", len(names), slices.Sorted(maps.Keys(names)))
			}
			t.Logf("一样：%d 个指标、%d 条序列；这台机器上没有的：%q", len(names), len(old), absent(names))
			return
		}
	}
	t.Errorf("Agent 少了 %d 条、多了 %d 条\n少了：\n%s\n多了：\n%s", len(missing), len(extra), strings.Join(missing, "\n"), strings.Join(extra, "\n"))
}

func notIn(a, b map[string]bool) (out []string) {
	for line := range a {
		if !b[line] {
			out = append(out, line)
		}
	}
	slices.Sort(out)
	return out
}

func absent(names map[string]bool) (out []string) {
	for _, name := range metrics.NodeExporterMetrics {
		if !names[name] {
			out = append(out, name)
		}
	}
	return out
}
