package agent

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"

	"AtlHyper/atlhyper_agent/embedded"
	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/model_v3/machine"
)

var thisMachine = collectorconfig.NodeFiles{Proc: "/proc", Sys: "/sys", Root: "/"}

const podToken = "/var/run/secrets/kubernetes.io/serviceaccount/token"

func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func params(t *testing.T) collectorconfig.AgentParams {
	t.Helper()
	return collectorconfig.AgentParams{
		NodeName: "node-1", NodeExporter: collectorconfig.NodeExporterParams{Files: thisMachine, Container: "agent"},
		Pod:        collectorconfig.PodParams{Name: "agent-x7k2p", Namespace: "observability", UID: "u1"},
		StationURL: "http://station.example.com:4318", Buffer: 15 * time.Minute, Memory: collectorconfig.MemoryParams{LimitMiB: 200, SpikeLimitMiB: 40},
		HealthAddress: freeAddress(t), MetricsAddress: freeAddress(t),
	}
}

// 生成的几种配置里用到的部件都编进来了，每一项设置都认得：少编一个、写错一项，程序在每台节点上都起不来
func TestComponents_KnowEveryGeneratedConfig(t *testing.T) {
	full := params(t)
	full.Kubelet.Address = "192.0.2.10:10250"
	full.Logs = collectorconfig.LogParams{Namespaces: []string{"shop"}, PositionDir: t.TempDir()}
	existing := full
	existing.NodeExporter = collectorconfig.NodeExporterParams{Address: "127.0.0.1:9100"}
	logsOnly := full
	logsOnly.NodeExporter, logsOnly.Kubelet = collectorconfig.NodeExporterParams{}, collectorconfig.KubeletParams{}
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}
	used, configs := map[string]bool{}, map[string][]byte{}
	for name, p := range map[string]collectorconfig.AgentParams{"都收": full, "用已有的 node-exporter": existing, "只收日志": logsOnly} {
		content, err := collectorconfig.Render(p)
		if err != nil {
			t.Fatal(err)
		}
		configs[name] = content
	}
	here := machineconfig.Here{Master: "http://192.0.2.10:8080", Token: "atlm_x", StateRoot: t.TempDir(), Runs: "/runs/*", Journal: true,
		DockerRoot: "/var/lib/docker", DockerSocket: "/var/run/docker.sock", AppsHTTP: 4318, AppsGRPC: 4317, Bridge: "172.17.0.1"}
	for _, dir := range []string{machineconfig.StateDir, machineconfig.DockerStateDir, machineconfig.AppsStateDir} { // 部件核对设置时就要目录在
		if err := os.Mkdir(filepath.Join(here.StateRoot, filepath.Base(dir)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, render := range map[string]func() ([]byte, error){
		"外面的机器": func() ([]byte, error) {
			return here.Machine(machine.Plan{Revision: "r1", Logs: machine.LogsAll, Files: []string{"/var/log/$x/*.log"}})
		},
		"外面的机器，看 Docker": here.Docker, "外面的机器，收应用的": here.Apps,
	} {
		content, err := render()
		if err != nil {
			t.Fatal(err)
		}
		configs[name] = content
	}
	for name, content := range configs {
		content = bytes.ReplaceAll(content, []byte(podToken), []byte(token)) // 这台机器上没有那个文件，部件核对设置时就要它在
		if err := embedded.Check(t.Context(), content); err != nil {
			t.Errorf("%s，核对设置：%v", name, err)
		}
		// 再真的建一遍各条管道。只有 kubeletstats 换成不登录：它一建就读 Pod 里的证书，路径写死在库里，这里给不了
		collector, err := embedded.NewCollector(bytes.ReplaceAll(content, []byte("auth_type: serviceAccount"), []byte("auth_type: none")), embedded.StopOnSignals)
		if err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		if err := collector.DryRun(t.Context()); err != nil {
			t.Errorf("%s，建管道：%v", name, err)
		}
		for _, id := range regexp.MustCompile(`(?m)^  ([a-z_]+)(/[a-z_]+)?:`).FindAllStringSubmatch(string(content), -1) {
			used[id[1]] = true
		}
	}
	factories, err := embedded.Components()
	if err != nil {
		t.Fatal(err)
	}
	var compiled []string
	for _, factory := range factories.Receivers { // 同一个部件可以有旧名字，按它现在的名字算
		compiled = append(compiled, factory.Type().String())
	}
	for _, factory := range factories.Processors { // 同一个部件可以有旧名字，按它现在的名字算
		compiled = append(compiled, factory.Type().String())
	}
	for _, factory := range factories.Exporters { // 同一个部件可以有旧名字，按它现在的名字算
		compiled = append(compiled, factory.Type().String())
	}
	for _, factory := range factories.Extensions { // 同一个部件可以有旧名字，按它现在的名字算
		compiled = append(compiled, factory.Type().String())
	}
	for _, kind := range compiled {
		if !used[kind] {
			t.Errorf("编进了 %s，没有一种配置用它", kind)
		}
	}
	if len(compiled) < 10 {
		t.Errorf("只数到 %d 种部件：%q", len(compiled), compiled)
	}
}

// 对照：没有编进来的部件、写错的设置，上面那种核对查得出来
func TestCheckSettings_SeesMistakes(t *testing.T) {
	content, err := collectorconfig.Render(params(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := embedded.Check(t.Context(), content); err != nil {
		t.Fatalf("原样的：%v", err)
	}
	for name, change := range map[string][2]string{
		"没有编进来": {"node_metrics:", "hostmetrics:"}, "写错了名字": {"node_name:", "nodename:"}, "少一项": {"job: node-exporter", `job: ""`},
	} {
		if err := embedded.Check(t.Context(), bytes.ReplaceAll(content, []byte(change[0]), []byte(change[1]))); err == nil {
			t.Errorf("%s：没有查出来", name)
		}
	}
}

// station 假的 Station：收下来的指标交给 got
func station(t *testing.T, got func(pmetric.Metrics)) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Errorf("不是 gzip：%v", err)
			return
		}
		raw, err := io.ReadAll(body)
		if err != nil {
			t.Error(err)
			return
		}
		request := pmetricotlp.NewExportRequest()
		if err := request.UnmarshalProto(raw); err != nil || r.URL.Path != "/v1/metrics" {
			t.Errorf("%s：%v", r.URL.Path, err)
			return
		}
		got(request.Metrics())
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// 真的跑起来：这台机器的读数带着机器名与 Pod 送到 Station，健康检查与自身的指标听在给的地址上；
// 停的时候手里那一批送完才退，不报错
func TestAgent_SendsThisMachineAndStopsCleanly(t *testing.T) {
	arrived, release := make(chan pmetric.Metrics, 10), make(chan struct{})
	finished := make(chan struct{}, 10)
	p := params(t)
	p.StationURL = station(t, func(md pmetric.Metrics) {
		arrived <- md
		<-release
		finished <- struct{}{}
	})
	letGo := sync.OnceFunc(func() { close(release) })
	t.Cleanup(letGo) // 中途失败时也放开，假的 Station 才关得掉
	content, err := collectorconfig.Render(p)
	if err != nil {
		t.Fatal(err)
	}
	collector, err := embedded.NewCollector(content, embedded.StopOnSignals)
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- collector.Run(context.Background()) }()

	var md pmetric.Metrics
	select {
	case md = <-arrived:
	case err := <-stopped:
		t.Fatalf("没有跑起来：%v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("30 秒没有送来")
	}
	resource := md.ResourceMetrics().At(0)
	for key, want := range map[string]string{
		"service.name": "node-exporter", "service.instance.id": "node-1", "server.address": "node-1", "server.port": "", "url.scheme": "http",
		"k8s.node.name": "node-1", "k8s.namespace.name": "observability", "k8s.pod.name": "agent-x7k2p", "k8s.pod.uid": "u1", "k8s.container.name": "agent",
	} {
		if got, ok := resource.Resource().Attributes().Get(key); !ok || got.AsString() != want {
			t.Errorf("资源属性 %s = %q（有 %v），要 %q", key, got.AsString(), ok, want)
		}
	}
	var names []string
	for _, m := range resource.ScopeMetrics().At(0).Metrics().All() {
		names = append(names, m.Name())
	}
	for _, want := range []string{"node_load1", "node_cpu_seconds_total", "node_filesystem_avail_bytes"} {
		if !slices.Contains(names, want) {
			t.Errorf("没有 %s：%q", want, names)
		}
	}

	if body := get(t, "http://"+p.HealthAddress+"/"); !strings.Contains(body, "Server available") {
		t.Errorf("健康检查回 %q", body)
	}
	if body := get(t, "http://"+p.MetricsAddress+"/metrics"); !strings.Contains(body, "otelcol_receiver_accepted_metric_points") {
		t.Error("自身的指标里没有收了多少")
	}

	go collector.Shutdown() // 它等到停完才回来
	select {
	case err := <-stopped:
		t.Fatalf("手里那一批还没送完就退了：%v", err)
	case <-time.After(500 * time.Millisecond):
	}
	letGo()
	select {
	case err := <-stopped:
		if err != nil {
			t.Errorf("停的时候报错：%v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("20 秒没有停下来")
	}
	select {
	case <-finished:
	default:
		t.Error("手里那一批没有送完")
	}
}

func get(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Error(err)
		return ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return string(body)
}

// 写进指标来源的是采集器的库的版本，不是我们的：与用官方程序时存下的一样
func TestLibraryVersion_FromGoMod(t *testing.T) {
	if got := embedded.LibraryVersion(); !regexp.MustCompile(`^0\.\d+\.\d+$`).MatchString(got) {
		t.Errorf("读到 %q", got)
	}
}
