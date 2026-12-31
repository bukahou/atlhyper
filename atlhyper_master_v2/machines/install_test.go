package machines

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/model_v3/machine"
)

// 下载的都核对校验和；脚本整个包在函数里，传到一半断掉的不会执行半截
func TestInstallScript_Shape(t *testing.T) {
	script := string(InstallScript())
	filled := string(installScript("4.1.0-abc", "mac-1234567", map[machine.Platform]string{machine.PlatformOf("", "amd64"): strings.Repeat("a", 64), {OS: "darwin", Arch: "arm64"}: strings.Repeat("c", 64)}))
	for _, line := range []string{"VERSION=4.1.0-abc", "VERSION=mac-1234567 # the one for Macs has a version of its own", "AGENT_SHA256_amd64=" + strings.Repeat("a", 64), "AGENT_SHA256_arm64=", "AGENT_SHA256_arm64=" + strings.Repeat("c", 64)} { // 没有带的那一种留空，脚本会说
		if !strings.Contains(filled, "\n"+line+"\n") {
			t.Errorf("没有写上 %s", line)
		}
	}
	if left := regexp.MustCompile(`(?m)^.*@[a-z0-9-]+(\.sh)?@.*$`).FindString(filled); left != "" {
		t.Errorf("还有没有换上的：%s", left)
	}
	if !strings.HasSuffix(script, "\nmain \"$@\"\n") {
		t.Error("最后一行才开始执行")
	}
	for i, line := range strings.Split(script, "\n") {
		if strings.Contains(line, "curl ") && strings.Contains(line, "$token") {
			t.Errorf("第 %d 行把令牌写在命令行上，同一台机器上的人都看得到", i+1)
		}
	}
	file := filepath.Join(t.TempDir(), "script.sh") // --help 说的正好是开头那一段：不少最后一句，不带出下面的代码
	if err := os.WriteFile(file, InstallScript(), 0o644); err != nil {
		t.Fatal(err)
	}
	help, err := exec.Command("sh", file, "--help").Output()
	if err != nil || !strings.HasPrefix(string(help), "Installs the AtlHyper Agent on this machine.") || !strings.Contains(string(help), machine.RerunCommand+"\n") || !strings.HasSuffix(string(help), " near the end.\n") {
		t.Errorf("--help：%v\n%s", err, help)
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
	content, err := machineconfig.RenderOfficial(NothingMore().plan(), machineconfig.OfficialPart{})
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
	if c.Exporters.OTLP.Endpoint != "${env:ATLHYPER_TO}/ingest" || c.Exporters.OTLP.Headers["Authorization"] != "Bearer ${env:ATLHYPER_TOKEN}" {
		t.Errorf("送到哪、带什么：%+v", c.Exporters.OTLP)
	}
	if q := c.Exporters.OTLP.Queue; q["storage"] != "file_storage" || q["num_consumers"] != 1.0 || q["batch"] != nil {
		t.Errorf("要存在磁盘上、一批一批按先后、不攒批：%v", q)
	}
}
