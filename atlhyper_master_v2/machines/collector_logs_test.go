package machines

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

type collectorSettings struct {
	Receivers  map[string]map[string]any `json:"receivers"`
	Processors map[string]map[string]any `json:"processors"`
	Exporters  map[string]struct {
		Endpoint string         `json:"endpoint"`
		Queue    map[string]any `json:"sending_queue"`
	} `json:"exporters"`
	Extensions map[string]map[string]any `json:"extensions"`
	Service    struct {
		Pipelines map[string]struct{ Receivers, Processors, Exporters []string } `json:"pipelines"`
	} `json:"service"`
}

func settingsOf(t *testing.T, c Collect, part ConfigPart) (collectorSettings, string) {
	t.Helper()
	content, err := renderCollectorConfig(c, part)
	if err != nil {
		t.Fatal(err)
	}
	var out collectorSettings
	if err := yaml.Unmarshal(content, &out); err != nil {
		t.Fatal(err)
	}
	for id, p := range out.Service.Pipelines { // 写了的都有，没用到的不写
		for _, name := range slices.Concat(p.Receivers) {
			if out.Receivers[name] == nil {
				t.Errorf("管道 %s 要的 %s 没有写", id, name)
			}
		}
		for _, name := range p.Processors {
			if out.Processors[name] == nil {
				t.Errorf("管道 %s 要的 %s 没有写", id, name)
			}
		}
	}
	return out, string(content)
}

// 只收指标的，与加日志之前一样：没有日志这一条
func TestCollectorConfig_MetricsOnly(t *testing.T) {
	c, _ := settingsOf(t, NothingMore(), ConfigPart{})
	if len(c.Receivers) != 1 || len(c.Exporters) != 1 || len(c.Service.Pipelines) != 1 {
		t.Errorf("多了东西：%v", c)
	}
}

// 日志另走一条、另排一队，攒成批再排；一批不会大过主控收得下的
func TestCollectorConfig_Logs(t *testing.T) {
	collect := Collect{Logs: LogsWarning, Docker: true, Files: []string{"/var/log/backup/*.log", "/var/log/$HOME.log"}}
	c, _ := settingsOf(t, collect, ConfigPart{})
	logs, metrics := c.Service.Pipelines["logs"], c.Service.Pipelines["metrics"]
	if !slices.Equal(logs.Receivers, []string{"journald", "file_log/files"}) || slices.Contains(metrics.Exporters, logs.Exporters[0]) || !slices.Equal(metrics.Receivers, []string{"prometheus"}) {
		t.Errorf("%+v", c.Service.Pipelines)
	}
	for name, e := range c.Exporters {
		if e.Queue["storage"] != "file_storage" || e.Queue["batch"] != nil || e.Endpoint != "${env:ATLHYPER_TO}/ingest" {
			t.Errorf("%s：%+v", name, e)
		}
	}
	if c.Exporters["otlp_http"].Queue["queue_size"] != 200.0*(1<<20) || c.Exporters["otlp_http/logs"].Queue["queue_size"] != 100.0*(1<<20) {
		t.Error("各自最多存多少与说明书写的不一样")
	}
	if logs.Processors[len(logs.Processors)-1] != "batch/logs" || c.Processors["batch/logs"]["send_batch_max_size"] != float64(logsPerBatch) || logsPerBatch*maxLogLine > maxBatchBytes {
		t.Errorf("一批最多 %d 字节，主控只收 %d", logsPerBatch*maxLogLine, maxBatchBytes)
	}
	if got := c.Receivers["journald"]["priority"]; got != "warning" {
		t.Errorf("系统日志收到 %v", got)
	}
	for _, name := range []string{"journald", "file_log/files"} { // 从装好那一刻起；读到哪了记在磁盘上，重启不重来
		if r := c.Receivers[name]; r["start_at"] != "end" || r["storage"] != "file_storage" {
			t.Errorf("%s %v", name, r)
		}
	}
	if include := c.Receivers["file_log/files"]["include"].([]any); include[1] != "/var/log/$$HOME.log" {
		t.Errorf("路径里的 $ 会被采集器当成变量：%v", include)
	}
	if _, content := settingsOf(t, collect, ConfigPart{NoJournal: true}); strings.Contains(content, "journald") {
		t.Error("没有 journalctl 的机器上写了这一项，采集器起不来")
	}
	if c, _ := settingsOf(t, Collect{Logs: LogsAll}, ConfigPart{}); c.Receivers["journald"]["priority"] != "debug" {
		t.Errorf("全部：%v", c.Receivers["journald"])
	}
}

// 看 Docker 的那一个只看 Docker，自己有自己的目录；脚本给得了它要的
func TestCollectorConfig_Docker(t *testing.T) {
	c, content := settingsOf(t, NothingMore(), ConfigPart{Docker: true})
	if len(c.Receivers) != 3 || c.Receivers["docker_stats"] == nil || c.Receivers["file_stats"]["include"] != "${env:DOCKER_ROOT}/containers/*" || c.Receivers["file_log/docker"] == nil {
		t.Errorf("%v", c.Receivers)
	}
	if c.Extensions["file_storage"]["directory"] != dockerStateDir {
		t.Errorf("两个采集器用了同一个目录：%v", c.Extensions)
	}
	if version, written := c.Receivers["docker_stats"]["api_version"]; !written || version != "" {
		t.Errorf("要与那台机器上的 Docker 商量用哪一版：%v", version)
	}
	script := string(InstallScript())
	for _, name := range regexp.MustCompile(`\$\{env:(\w+)\}`).FindAllStringSubmatch(content, -1) {
		if !strings.Contains(script, name[1]+"=") {
			t.Errorf("脚本没有给 %s", name[1])
		}
	}
	for _, line := range []string{"\nDOCKER_STATE=" + dockerStateDir + "\n", "\nStateDirectory=${DOCKER_STATE##*/}\n"} {
		if !strings.Contains(script, line) {
			t.Errorf("脚本里没有 %q", line)
		}
	}
}
