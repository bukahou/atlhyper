package machines

import (
	"bytes"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"AtlHyper/model_v3/metrics"
)

// 与集群里每台节点上的用同一版、同样的参数：同一张页面上，机器与节点的数才比得
func TestInstallScript_SameAsNodesInChart(t *testing.T) {
	script := string(InstallScript())
	read := func(path string) string {
		content, err := os.ReadFile("../../deploy/helm/atlhyper/" + path)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	values, daemonSet := read("values.yaml"), read("templates/agent/daemonset.yaml")
	for variable, image := range map[string]string{
		"NODE_EXPORTER_VERSION": `node-exporter:v([0-9.]+)`,
		"COLLECTOR_VERSION":     `opentelemetry-collector-contrib:([0-9.]+)`,
	} {
		want := regexp.MustCompile(image).FindStringSubmatch(values)[1]
		if !strings.Contains(script, "\n"+variable+"="+want+"\n") {
			t.Errorf("安装包里 %s 是 %s，脚本里不是", variable, want)
		}
	}
	flags := regexp.MustCompile(`--collector\.\S+`).FindAllString(daemonSet, -1)
	if len(flags) != 2 {
		t.Fatalf("安装包里的参数变了：%q", flags)
	}
	for _, flag := range flags {
		// systemd 的服务文件里 $$ 才是一个 $，脚本里又各要一个反斜杠
		if want := strings.ReplaceAll(flag, "$", `\$\$`); !strings.Contains(script, want) {
			t.Errorf("脚本里没有安装包里的参数 %s", want)
		}
	}
}

// 下载的都核对校验和；脚本整个包在函数里，传到一半断掉的不会执行半截
func TestInstallScript_Shape(t *testing.T) {
	script := string(InstallScript())
	if sums := regexp.MustCompile(`(?m)^\w+_SHA256_(amd64|arm64)(_k8s|_contrib)?=[0-9a-f]{64}$`).FindAllString(script, -1); len(sums) != 6 {
		t.Errorf("三个程序、两种架构要有六个校验和：%q", sums)
	}
	if !strings.HasSuffix(script, "\nmain \"$@\"\n") {
		t.Error("最后一行才开始执行")
	}
	for i, line := range strings.Split(script, "\n") {
		if strings.Contains(line, "curl ") && strings.Contains(line, "$token") {
			t.Errorf("第 %d 行把令牌写在命令行上，同一台机器上的人都看得到", i+1)
		}
	}
	for _, shell := range []string{"sh", "bash"} {
		cmd := exec.Command(shell, "-n")
		cmd.Stdin = bytes.NewReader(InstallScript())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s 说语法不对：%s", shell, out)
		}
	}
}

func TestCollectorConfig(t *testing.T) {
	content, err := renderCollectorConfig(NothingMore(), ConfigPart{})
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Exporters struct {
			OTLP struct {
				Endpoint string            `json:"endpoint"`
				Headers  map[string]string `json:"headers"`
				Queue    map[string]any    `json:"sending_queue"`
			} `json:"otlp_http"`
		} `json:"exporters"`
	}
	if err := yaml.Unmarshal(content, &c); err != nil {
		t.Fatal(err)
	}
	// 用到的变量脚本都给
	for _, name := range regexp.MustCompile(`\$\{env:(\w+)\}`).FindAllStringSubmatch(string(content), -1) {
		if !strings.Contains(string(InstallScript()), name[1]+"=") {
			t.Errorf("脚本没有给 %s", name[1])
		}
	}
	if c.Exporters.OTLP.Endpoint != "${env:ATLHYPER_TO}/ingest" || c.Exporters.OTLP.Headers["Authorization"] != "Bearer ${env:ATLHYPER_TOKEN}" {
		t.Errorf("送到哪、带什么：%+v", c.Exporters.OTLP)
	}
	if q := c.Exporters.OTLP.Queue; q["storage"] != "file_storage" || q["num_consumers"] != 1.0 || q["batch"] != nil {
		t.Errorf("要存在磁盘上、一批一批按先后、不攒批：%v", q)
	}
	job := scrapeJobs(t)[0]
	keep := job.MetricRelabel[len(job.MetricRelabel)-1]
	if keep.Action != "keep" || !relabelMatches(keep, metrics.MetricOSInfo) || !relabelMatches(keep, "node_load1") || relabelMatches(keep, "go_goroutines") {
		t.Errorf("只留用得到的：%+v", keep)
	}
	if !slices.ContainsFunc(job.MetricRelabel, func(r relabel) bool { return r.Action == "drop" && relabelMatches(r, "node_network_up;docker0") }) {
		t.Error("容器的虚拟网卡不送")
	}
	if !strings.Contains(string(InstallScript()), "STATE="+machineStateDir+" ") {
		t.Error("脚本与配置说的不是同一个目录")
	}
}

// scrapeJobs 配置里的几份抓取
func scrapeJobs(t *testing.T) []scrapeJob {
	t.Helper()
	content, err := renderCollectorConfig(NothingMore(), ConfigPart{})
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Receivers struct {
			Prometheus struct {
				Config struct {
					Jobs []scrapeJob `json:"scrape_configs"`
				} `json:"config"`
			} `json:"prometheus"`
		} `json:"receivers"`
	}
	if err := yaml.Unmarshal(content, &c); err != nil {
		t.Fatal(err)
	}
	return c.Receivers.Prometheus.Config.Jobs
}

func relabelMatches(rule relabel, value string) bool {
	return regexp.MustCompile("^(?:" + rule.Regex + ")$").MatchString(value)
}
