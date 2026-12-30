package machines

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"AtlHyper/model_v3/metrics"
)

// 装到机器上的 atlhyper-run 与仓里这一份一字不差：放在安装脚本里时，引号、变量都不能被那一层先解释掉
func TestInstallScript_CarriesRunCommand(t *testing.T) {
	script := string(InstallScript())
	if strings.Contains(script, runCommandHere) {
		t.Fatal("没有换上 atlhyper-run 的内容")
	}
	begin, end := strings.Index(script, "\nwrite_run_command() {\n"), strings.Index(script, "\nATLHYPER_RUN\n}\n")
	if begin < 0 || end < begin {
		t.Fatal("安装脚本里写 atlhyper-run 的那一段换了写法")
	}
	work := t.TempDir()
	cmd := exec.Command("sh", "-c", "work="+work+script[begin:end]+"\nATLHYPER_RUN\n}\nwrite_run_command")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got, err := os.ReadFile(filepath.Join(work, "atlhyper-run")); err != nil || !bytes.Equal(got, runCommand) {
		t.Errorf("写出来的不一样（%v）：\n%s", err, got)
	}
	notes := regexp.MustCompile(`(?m)^_ar_notes=(\S+) `).FindSubmatch(runCommand)
	if notes == nil || !strings.Contains(script, "\nRUNS="+string(notes[1])+" ") {
		t.Errorf("两边说的放记录的目录不一样：%q", notes)
	}
}

// 读指标的那两份抓取：要的采集项脚本都开着，抓回来的正好够用
func TestCollectorConfig_ScrapesScriptsApart(t *testing.T) {
	jobs := scrapeJobs(t)
	if len(jobs) != 2 {
		t.Fatalf("%d 份抓取", len(jobs))
	}
	hardware, scripts := jobs[0], jobs[1]
	if overlap := slices.ContainsFunc(scripts.Params["collect[]"], func(c string) bool { return slices.Contains(hardware.Params["collect[]"], c) }); overlap || len(hardware.Params["collect[]"]) == 0 {
		t.Errorf("两份都抓的：%q %q", hardware.Params, scripts.Params)
	}
	if scripts.Interval != "60s" || !slices.Equal(scripts.Params["collect[]"], []string{"systemd", "textfile"}) {
		t.Errorf("脚本那一份 %+v", scripts)
	}
	keep := scripts.MetricRelabel[len(scripts.MetricRelabel)-1]
	for _, name := range metrics.ScriptMetrics() {
		if keep.Action != "keep" || !relabelMatches(keep, name) {
			t.Errorf("%s 没有留", name)
		}
	}
	for _, name := range []string{"node_load1", "node_systemd_units", "node_systemd_socket_accepted_connections_total", "node_textfile_mtime_seconds", "anything_else"} {
		if relabelMatches(keep, name) {
			t.Errorf("%s 用不到，却留着", name)
		}
	}
	script := string(InstallScript())
	for _, flag := range []string{" --collector.systemd ", " --collector.systemd.unit-include=.+[.](service|timer) ", " --collector.textfile.directory=$RUNS/*\n"} {
		if !strings.Contains(script, flag) {
			t.Errorf("脚本里没有 %q", flag)
		}
	}
}
