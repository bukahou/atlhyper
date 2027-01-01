package machines

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/model_v3/machine"
)

// 说明书里说内存最多多少、要多少空闲、多久算没有声音、几条命令怎么写，与脚本、与这里的一样
func TestREADME_MatchesInstaller(t *testing.T) {
	script := string(InstallScript())
	setting := func(name string) string {
		m := regexp.MustCompile(`(?m)^` + name + `=(\S+)`).FindStringSubmatch(script)
		if m == nil {
			t.Fatalf("脚本里没有 %s", name)
		}
		return m[1]
	}
	facts := []string{
		setting("NEEDED_MB") + " MB", setting("NEEDED_DOCKER_MB") + " MB", setting("NEEDED_APPS_MB") + " MB", fmt.Sprintf("%d MB", machineconfig.ServiceMemoryMiB), "`" + setting("AGENT_USER") + "`",
		"curl -fsSLo atlhyper-machine.sh https://atlhyper.example.com/machines/install.sh && sudo sh atlhyper-machine.sh --to https://atlhyper.example.com --token atlm_",
		"sudo sh atlhyper-machine.sh --remove", "sudo sh atlhyper-machine.sh --update", "`" + machine.RerunCommand + "`", "`--no-remote-updates`", "`--remote-updates`", setting("RUN_COMMAND") + " sync-orders -- ", "sudo atlhyper-run --allow <",
		// 接应用：端口、每分钟的上限、最多几个服务、存多少
		"OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318", "http://host.docker.internal:4318", "14318", "24317", fmt.Sprintf("%d MB", machine.MaxAppTraceBytesPerMinute>>20), "50", fmt.Sprintf("%d MB", machineconfig.MaxStoredApps>>20), machine.OutsideNamespace,
		"sudo systemctl disable --now " + setting("DISKS_TIMER"),
	}
	minutes := map[string]string{"README.md": "After %d minutes", "docs/static/readme/README_zh.md": "满 %d 分钟", "docs/static/readme/README_ja.md": "%d 分たつと"}
	for path, silent := range minutes {
		content, err := os.ReadFile(filepath.Join("..", "..", path))
		if err != nil {
			t.Fatal(err)
		}
		for _, fact := range append(facts, fmt.Sprintf(silent, int(SilentAfter.Minutes()))) {
			if !strings.Contains(string(content), fact) {
				t.Errorf("%s 里没有「%s」", path, fact)
			}
		}
	}
}
