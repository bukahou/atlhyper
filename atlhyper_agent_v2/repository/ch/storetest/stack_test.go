//go:build realstore

package storetest

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"sigs.k8s.io/yaml"

	"AtlHyper/atlhyper_agent_v2/sdk"
	chclient "AtlHyper/atlhyper_agent_v2/sdk/impl/clickhouse"
	"AtlHyper/atlhyper_station/collectorconfig"
)

// 几个镜像的版本：ClickHouse 由流水线给（安装包默认的与准备换成的各一次）
var (
	clickhouseImage = flag.String("clickhouse", "", "ClickHouse 的镜像；不给用安装包里写着的")
	chartValues     = flag.String("values", "../../../../deploy/helm/atlhyper/values.yaml", "安装包的默认设置")
)

const (
	stationURL  = "http://127.0.0.1:4318"
	scrapeEvery = 2 * time.Second // 抓假的入口多久一次；真的配置里是 15 秒
)

// images 安装包里写着的几个镜像
type images struct {
	Station struct {
		ClickHouse struct{ Image string }
	}
}

func chartImages(t testing.TB) images {
	t.Helper()
	raw, err := os.ReadFile(*chartValues)
	if err != nil {
		t.Fatal(err)
	}
	var out images
	if err := yaml.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if *clickhouseImage != "" {
		out.Station.ClickHouse.Image = *clickhouseImage
	}
	if out.Station.ClickHouse.Image == "" {
		t.Fatalf("安装包里没有读出镜像：%+v", out)
	}
	return out
}

// runContainer 用宿主机的网络起一个容器，测试结束时删掉；失败时把它最后的日志打出来
func runContainer(t testing.TB, name string, args ...string) {
	t.Helper()
	name = "atlhyper-storetest-" + name
	_ = exec.Command("docker", "rm", "-f", name).Run()
	full := append([]string{"run", "-d", "--name", name, "--network", "host"}, args...)
	if out, err := exec.Command("docker", full...).CombinedOutput(); err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(full, " "), err, out)
	}
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("docker", "logs", "--tail", "60", name).CombinedOutput()
			t.Logf("%s 最后的日志：\n%s", name, out)
		}
		_ = exec.Command("docker", "rm", "-f", name).Run()
	})
}

func waitFor(t testing.TB, what string, limit time.Duration, ready func() bool) {
	t.Helper()
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(time.Second) {
		if ready() {
			return
		}
	}
	t.Fatalf("等了 %s，%s", limit, what)
}

func answers(url string) func() bool {
	return func() bool {
		resp, err := http.Get(url)
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode < 300
	}
}

// startStack 起 ClickHouse、Station 的采集器与机器上的 Agent，回一个连着库的客户端与那个采集器。
// 库里的表由采集器自己建；targets 是假的入口，任务名 → 地址
func startStack(t testing.TB, targets map[string]string) (sdk.ClickHouseStore, *embeddedProcess) {
	t.Helper()
	image := chartImages(t)
	// 默认用户没有密码、只许本机连，与 Station 的 Pod 里一样
	runContainer(t, "clickhouse", image.Station.ClickHouse.Image)
	waitFor(t, "ClickHouse 没有起来", 90*time.Second, answers("http://127.0.0.1:8123/ping"))
	collector := startEmbedded(t, withoutCluster(t, stationParams("atlhyper"), targets))

	startAgent(t, stationURL)

	client, err := chclient.NewClient("clickhouse://127.0.0.1:9000", "atlhyper", 30*time.Second, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, collector
}

func stationParams(database string) collectorconfig.StationParams {
	return collectorconfig.StationParams{
		ClusterName: clusterName,
		ClickHouse:  collectorconfig.ClickHouseParams{Address: "127.0.0.1:9000", Database: database, Retention: 168 * time.Hour},
		Scrape:      collectorconfig.ScrapeParams{Ingress: true, CiliumEnvoy: true},
		Memory:      collectorconfig.MemoryParams{LimitMiB: 700, SpikeLimitMiB: 150},
		Queue:       collectorconfig.QueueParams{Size: 200, Consumers: 4},
	}
}

func waitCollector(t testing.TB) {
	t.Helper()
	waitFor(t, "Station 的采集器没有起来", 90*time.Second, answers("http://127.0.0.1:13133/"))
}

// embeddedProcess 编在 Station 里的那一个采集器，在这台机器上跑成一个进程
type embeddedProcess struct {
	program, config string
	running         *exec.Cmd
	said            bytes.Buffer
}

func (p *embeddedProcess) start(t testing.TB) {
	t.Helper()
	p.running = exec.Command(p.program, p.config)
	p.running.Stdout, p.running.Stderr = &p.said, &p.said
	if err := p.running.Start(); err != nil {
		t.Fatal(err)
	}
	waitCollector(t)
}

// stop 与 K8s 停容器一样：先叫它停，一分钟还没停完就强制结束
func (p *embeddedProcess) stop(t testing.TB) {
	t.Helper()
	if p.running == nil {
		return
	}
	_ = p.running.Process.Signal(syscall.SIGTERM)
	force := time.AfterFunc(time.Minute, func() { _ = p.running.Process.Kill() })
	defer force.Stop()
	if err := p.running.Wait(); err != nil {
		t.Errorf("采集器没有好好停下：%v", err)
	}
	p.running = nil
}

// startEmbedded 编出来、跑到测试结束
func startEmbedded(t testing.TB, config []byte) *embeddedProcess {
	t.Helper()
	dir := t.TempDir()
	p := &embeddedProcess{program: filepath.Join(dir, "collect"), config: filepath.Join(dir, "collector.yaml")}
	if err := os.WriteFile(p.config, config, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-tags", "remove_all_sd,enable_kubernetes_sd", "-o", p.program, "./testdata/collectfile").CombinedOutput(); err != nil {
		t.Fatalf("编采集器：%v\n%s", err, out)
	}
	t.Cleanup(func() {
		p.stop(t)
		if t.Failed() {
			t.Logf("采集器最后说的：\n%s", p.said.Bytes()[max(0, p.said.Len()-8000):])
		}
	})
	p.start(t)
	return p
}

// officialCollector 官方采集器的镜像，与编进来的库同一版
func officialCollector(t testing.TB) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Version}}", "go.opentelemetry.io/collector/otelcol").Output()
	if err != nil {
		t.Fatal(err)
	}
	return "docker.io/otel/opentelemetry-collector-contrib:" + strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
}

func startOfficial(t testing.TB, name string, config []byte) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil { // 采集器的容器不是这个用户
		t.Fatal(err)
	}
	t.Helper()
	path := filepath.Join(dir, "collector.yaml")
	if err := os.WriteFile(path, config, 0o644); err != nil {
		t.Fatal(err)
	}
	runContainer(t, name+"-collector", "-v", path+":/conf/collector.yaml:ro", officialCollector(t), "--config=/conf/collector.yaml")
}

// withoutCluster 生成出来的配置里只改与 K8s 有关的两处：去掉按 Pod 补信息的那一步（没有 K8s 可问，数据自己带着），
// 找 Pod 换成写死的地址。换名字、换单位、写库的部分一个字都不动
func withoutCluster(t testing.TB, params collectorconfig.StationParams, targets map[string]string) []byte {
	t.Helper()
	raw, err := collectorconfig.Render(params)
	if err != nil {
		t.Fatal(err)
	}
	var tree map[string]any
	if err := yaml.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	const podInfo = "k8s_attributes"
	delete(tree["processors"].(map[string]any), podInfo)
	pipelines := tree["service"].(map[string]any)["pipelines"].(map[string]any)
	for _, p := range pipelines {
		pipeline := p.(map[string]any)
		var kept []any
		for _, id := range pipeline["processors"].([]any) {
			if id != podInfo {
				kept = append(kept, id)
			}
		}
		pipeline["processors"] = kept
	}
	jobs := tree["receivers"].(map[string]any)["prometheus/ingress"].(map[string]any)["config"].(map[string]any)["scrape_configs"].([]any)
	if len(jobs) != len(targets) {
		t.Fatalf("配置里有 %d 种入口，这里造了 %d 种", len(jobs), len(targets))
	}
	for _, j := range jobs {
		job := j.(map[string]any)
		address, ok := targets[fmt.Sprint(job["job_name"])]
		if !ok {
			t.Fatalf("没有造 %v 的假入口", job["job_name"])
		}
		delete(job, "kubernetes_sd_configs")
		delete(job, "relabel_configs")
		job["scrape_interval"] = scrapeEvery.String()
		job["static_configs"] = []any{map[string]any{"targets": []any{address}, "labels": map[string]any{"node": nodeName}}}
	}
	out, err := yaml.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// failures 记下没跑成的每一条查询：有的方法查失败只记一条日志、照样交出别的，看返回值看不出来
type failures struct {
	sdk.ClickHouseClient
	seen []string
}

func (f *failures) note(query string, err error) {
	if err != nil {
		f.seen = append(f.seen, fmt.Sprintf("%v\n%s", err, strings.TrimSpace(query)))
	}
}

func (f *failures) Query(ctx context.Context, query string, args ...any) (sdk.Rows, error) {
	rows, err := f.ClickHouseClient.Query(ctx, query, args...)
	if err != nil {
		f.note(query, err)
		return nil, err
	}
	return &notedRows{rows, f, query}, nil
}

func (f *failures) QueryRow(ctx context.Context, query string, args ...any) sdk.Row {
	return &notedRow{f.ClickHouseClient.QueryRow(ctx, query, args...), f, query}
}

type notedRows struct {
	sdk.Rows
	f     *failures
	query string
}

func (r *notedRows) Scan(dest ...any) error {
	err := r.Rows.Scan(dest...)
	r.f.note(r.query, err)
	return err
}

func (r *notedRows) Err() error {
	err := r.Rows.Err()
	r.f.note(r.query, err)
	return err
}

type notedRow struct {
	sdk.Row
	f     *failures
	query string
}

func (r *notedRow) Scan(dest ...any) error {
	err := r.Row.Scan(dest...)
	r.f.note(r.query, err)
	return err
}
