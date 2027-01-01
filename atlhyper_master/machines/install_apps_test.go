package machines

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"AtlHyper/model_v3/machine"
)

// runPart 把安装脚本里的函数都读进来，最后不跑 main，跑 rest
func runPart(t *testing.T, script, rest string) string {
	t.Helper()
	body, found := strings.CutSuffix(script, "\nmain \"$@\"\n")
	if !found {
		t.Fatal("安装脚本的最后一行换了写法")
	}
	file := filepath.Join(t.TempDir(), "script.sh")
	if err := os.WriteFile(file, []byte(body+"\n"+rest), 0o644); err != nil {
		t.Fatal(err)
	}
	var said string
	for _, shell := range []string{"dash", "bash"} {
		out, err := exec.Command(shell, file).CombinedOutput()
		if err != nil {
			t.Fatalf("%s：%v\n%s", shell, err, out)
		}
		if said != "" && said != string(out) {
			t.Errorf("dash 与 bash 不一样：\n%s\n%s", said, out)
		}
		said = string(out)
	}
	return said
}

// 应用已经在往哪两个端口送：早先装的那几个服务用着的，换过来以后照旧；没有收过的不写
func TestInstallScript_KeepsThePortsInUse(t *testing.T) {
	for name, tc := range map[string]struct{ file, content, want string }{
		"早先的装法":   {"apps.env", "APPS_HTTP_PORT=14318\nAPPS_GRPC_PORT=14317\nAPPS_DOCKER=172.17.0.1\n", "APPS_HTTP_PORT=14318\nAPPS_GRPC_PORT=14317\n"},
		"现在的装法":   {"agent.env", "ATLHYPER_GRANTED=\nAPPS_HTTP_PORT=24318\nAPPS_GRPC_PORT=24317\n", "APPS_HTTP_PORT=24318\nAPPS_GRPC_PORT=24317\n"},
		"没有收过应用的": {"port.env", "NODE_EXPORTER_PORT=19110\n", ""},
	} {
		settings := t.TempDir()
		if err := os.WriteFile(filepath.Join(settings, tc.file), []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}
		if said := runPart(t, string(InstallScript()), "SETTINGS="+settings+"\nport_before APPS_HTTP_PORT\nport_before APPS_GRPC_PORT\n"); said != tc.want {
			t.Errorf("%s：%q，要 %q", name, said, tc.want)
		}
	}
}

// 容器里连得到的地址从 Docker 问；答的不是地址就不写，程序自己会去找
func TestInstallScript_DockerAddress(t *testing.T) {
	for answer, want := range map[string]string{"echo '172.17.0.1 '": "APPS_DOCKER=172.17.0.1\n", "echo 'fd00::1 172.18.0.1 '": "APPS_DOCKER=172.18.0.1\n", "echo '<no value>'": "", "return 1": ""} {
		if said := runPart(t, string(InstallScript()), "docker() { "+answer+"; }\ndocker_address\n"); said != want {
			t.Errorf("%s：%q，要 %q", answer, said, want)
		}
	}
}

// 程序说的「现在怎样」翻成给人看的几句；说的与程序写的是同一份
func TestInstallScript_SaysWhatTheAgentReports(t *testing.T) {
	everything := machine.Report{Revision: "ab", Program: "4.1.0", Timers: machine.ReadOK, Logs: machine.ReadOK, Docker: machine.ReadOK, DockerLogs: "journald", Apps: machine.ReadOK, AppsHTTP: 14318, AppsGRPC: 14317, AppsDocker: "172.17.0.1",
		Files: []machine.FileState{{Path: "/var/log/a b.log", State: machine.ReadOK}, {Path: "/srv/*.log", State: machine.ReadMissing}, {Path: "/x/y.log", State: machine.ReadDenied}}}
	for name, tc := range map[string]struct {
		report machine.Report
		level  string
		says   []string
		quiet  string
	}{
		"都读得了": {everything, "warning", []string{"warnings and above", "Collecting the containers", `hands them to "journald"`, "Collecting /var/log/a b.log.", "No such file yet: /srv/*.log", "Not allowed to read /x/y.log",
			"on 127.0.0.1 and, for containers, on 172.17.0.1: port 14318 (HTTP) and 14317 (gRPC)", "http://127.0.0.1:14318", "http://172.17.0.1:14318"}, "timers"},
		"都读不了": {machine.Report{Revision: "ab", Timers: machine.ReadDenied, Logs: machine.ReadDenied, Docker: machine.ReadDenied, Apps: machine.ReadDenied}, "all",
			[]string{"timers of systemd are not collected", "systemd-journal cannot read it", "no group docker", "are all in use"}, "OTEL_EXPORTER"},
		"没有的": {machine.Report{Revision: "ab", Logs: machine.ReadMissing, Docker: machine.ReadMissing}, "all", []string{"no journalctl", "as soon as it is"}, "applications"},
		"没有选": {machine.Report{Revision: "ab", Timers: machine.ReadOK}, "off", nil, "o"},
	} {
		dir := t.TempDir()
		for file, content := range map[string]string{"report": tc.report.Encode(), "plan": "logs=" + tc.level + "\n"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		said := runPart(t, string(InstallScript()), "RUNTIME="+dir+" work="+dir+"\nufw() { :; }\nsay_what_is_collected\n")
		for _, sentence := range tc.says {
			if !strings.Contains(said, sentence) {
				t.Errorf("%s：没有说 %q：\n%s", name, sentence, said)
			}
		}
		if strings.Contains(said, tc.quiet) {
			t.Errorf("%s：不该说 %q：\n%s", name, tc.quiet, said)
		}
	}
}

// 手里的脚本与主控现在给的不一样时改用主控的，参数照样带过去，回它的退出码；答的不是脚本就不用
func TestInstallScript_UsesTheLatest(t *testing.T) {
	latest := "#!/bin/sh\nAGENT_UNIT=atlhyper-machine-agent.service\necho \"新的 $* $ATLHYPER_SCRIPT\"\nexit 3\n"
	for name, tc := range map[string]struct{ answer, want string }{
		"不一样":   {latest, "using that one.\n新的 --update"},
		"答的是网页": {"<html>", "接着用这一份"},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "answer"), []byte(tc.answer), 0o644); err != nil {
			t.Fatal(err)
		}
		said := runPart(t, string(InstallScript()), "work="+dir+" to=http://192.0.2.10\nask() { cat "+dir+"/answer >\"$2\"; code=200; }\n(use_latest_script --update; echo 接着用这一份) || [ $? = 3 ]\n")
		if !strings.Contains(said, tc.want) {
			t.Errorf("%s：%s", name, said)
		}
	}
}

// 装着的程序核对过才跑的那一份（atlhyper_agent/reinstall 给它 ATLHYPER_SCRIPT），不再去主控要一份来换
func TestInstallScript_CheckedOneIsNotExchanged(t *testing.T) {
	said := runPart(t, "#!/bin/sh\nATLHYPER_SCRIPT=atlhyper-machine.sh\n"+string(InstallScript()), "work="+t.TempDir()+" to=http://192.0.2.10\nask() { echo 去要了; exit 9; }\n(use_latest_script --update; echo 就用这一份)\necho \"叫 $script\"\n")
	if said != "就用这一份\n叫 atlhyper-machine.sh\n" {
		t.Errorf("%s", said)
	}
}

// 早先那几个服务停下、拿掉，存着没送完的留在原处；别人的一个都不碰
func TestInstallScript_ReplacesOldServices(t *testing.T) {
	units := t.TempDir()
	for _, unit := range []string{"atlhyper-machine-collector.service", "atlhyper-machine-node-exporter.service", "node-exporter.service"} {
		if err := os.WriteFile(filepath.Join(units, unit), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runPart(t, string(InstallScript()), "UNITS="+units+"\nsystemctl() { echo \"$*\" >>"+units+"/asked; }\nstop_old_services\n")
	left, _ := filepath.Glob(units + "/*.service")
	asked, _ := os.ReadFile(units + "/asked")
	if len(left) != 1 || filepath.Base(left[0]) != "node-exporter.service" {
		t.Errorf("留下的 %q", left)
	}
	if want := "disable --now atlhyper-machine-collector.service\ndisable --now atlhyper-machine-node-exporter.service\n"; string(asked) != want { // 第二种 shell 跑的时候已经没有了
		t.Errorf("停了 %q", asked)
	}
}

// 机器上本来就有别人装的 node-exporter 与采集器：拿掉我们的，它们的服务没有停、文件一个不少
func TestInstallScript_RemoveLeavesOthersAlone(t *testing.T) {
	root := t.TempDir()
	script := string(InstallScript())
	for _, place := range []string{"/opt/", "/etc/", "/var/lib/", "/usr/local/bin/"} {
		script = regexp.MustCompile(`(?m)^([A-Z_]+=)`+place).ReplaceAllString(script, "${1}"+root+place)
	}
	others := []string{"/etc/systemd/system/node-exporter.service", "/etc/systemd/system/node_exporter.service", "/etc/systemd/system/otelcol-contrib.service", "/usr/local/bin/node_exporter", "/usr/bin/otelcol-contrib",
		"/etc/otelcol-contrib/config.yaml", "/var/lib/node_exporter/textfile/a.prom", "/opt/node_exporter/node_exporter", "/var/lib/atlhyper-other/x"}
	ours := []string{"/etc/systemd/system/atlhyper-machine-node-exporter.service", "/etc/systemd/system/atlhyper-machine-collector.service", "/etc/systemd/system/atlhyper-machine-docker.service", "/etc/systemd/system/atlhyper-machine-apps.service", "/etc/systemd/system/atlhyper-machine-agent.service", "/etc/systemd/system/atlhyper-machine-update.service", "/etc/systemd/system/atlhyper-machine-update.path",
		"/opt/atlhyper-machine/bin/atlhyper-agent", "/opt/atlhyper-machine/trying", "/opt/atlhyper-machine/outcome", "/etc/atlhyper-machine/connection.env", "/var/lib/atlhyper-machine/x", "/var/lib/private/atlhyper-machine-apps/x", "/var/lib/atlhyper-machine-docker/x", "/var/lib/atlhyper-machine-runs/root/a.prom", "/usr/local/bin/atlhyper-run"}
	put := func() {
		for _, file := range append(others, ours...) {
			if err := os.MkdirAll(filepath.Dir(root+file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(root+file, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	put()
	said := runPart(t, script, `
in_use() { :; }
systemctl() { echo "systemctl $*" >>`+root+`/asked; }
userdel() { echo "userdel $*" >>`+root+`/asked; }
groupdel() { :; }
for file in `+strings.Join(ours, " ")+`; do mkdir -p "`+root+`$(dirname $file)"; echo x >"`+root+`$file"; done
remove_everything
`)
	for _, file := range others {
		if _, err := os.Stat(root + file); err != nil {
			t.Errorf("别人的 %s 没了", file)
		}
	}
	for _, file := range ours {
		if _, err := os.Stat(root + file); err == nil {
			t.Errorf("我们的 %s 还在", file)
		}
	}
	asked, _ := os.ReadFile(root + "/asked")
	for _, line := range strings.Split(strings.TrimSpace(string(asked)), "\n") {
		if line != "systemctl daemon-reload" && !strings.Contains(line, "atlhyper-machine") {
			t.Errorf("动了别人的：%s", line)
		}
	}
	if !strings.Contains(said, "Removed the AtlHyper Agent") || !strings.Contains(said, "is as it was") {
		t.Errorf("没有说清只拿掉我们装的：%s", said)
	}
}
