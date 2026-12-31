package machines

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"AtlHyper/common/agentrelease"
)

// 装到机器上的 atlhyper-run 与仓里这一份一字不差：放在安装脚本里时，引号、变量都不能被那一层先解释掉
func TestInstallScript_CarriesRunCommand(t *testing.T) {
	script := string(InstallScript())
	if strings.Contains(script, agentrelease.RunCommandHere) {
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
