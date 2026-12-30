package machines

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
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

// 收应用的口：标准的端口让人占了就换一对；三对都占了只少这一样，别的照装；容器里连得到的地址从 Docker 问
func TestInstallScript_AppPorts(t *testing.T) {
	for name, tc := range map[string]struct{ plan, taken, docker, want string }{
		"没有选":                {"logs=off", "", "echo 172.17.0.1", "take= state= http= grpc= docker="},
		"都空着，没有 Docker":      {"apps=true", "", "return 1", "take=yes state= http=4318 grpc=4317 docker="},
		"有 Docker":           {"apps=true", "", "echo '172.17.0.1 '", "take=yes state= http=4318 grpc=4317 docker=172.17.0.1"},
		"Docker 的网桥还有 IPv6":  {"apps=true", "", "echo 'fd00::1 172.18.0.1 '", "take=yes state= http=4318 grpc=4317 docker=172.18.0.1"},
		"Docker 答的不是地址":      {"apps=true", "", "echo '<no value>'", "take=yes state= http=4318 grpc=4317 docker="},
		"只占了 gRPC 的那个，两个一起换": {"apps=true", "4317", "return 1", "take=yes state= http=14318 grpc=14317 docker="},
		"前两对都有人占":            {"apps=true", "4318 14317", "return 1", "take=yes state= http=24318 grpc=24317 docker="},
		"三对都有人占：这一样不收，说清是哪几个": {"apps=true", "4318 14317 24318", "return 1", "take= state=denied http= grpc=24317 docker="},
	} {
		said := runPart(t, string(InstallScript()), `
plan() { echo '`+tc.plan+`' | sed -n "s/^$1=//p"; }
port_taken() { case " `+tc.taken+` " in *" $1 "*) return 0 ;; esac; return 1; }
docker() { `+tc.docker+`; }
SETTINGS=/nonexistent take_apps='' apps_state='' apps_docker='' apps_http='' apps_grpc=''
check_apps
echo "--- take=$take_apps state=$apps_state http=$apps_http grpc=$apps_grpc docker=$apps_docker"
`)
		if !strings.HasSuffix(said, "--- "+tc.want+"\n") || strings.Contains(tc.want, "denied") != strings.Contains(said, "all in use") {
			t.Errorf("%s：\n%s要 %s", name, said, tc.want)
		}
	}
}

// 网桥的地址还没有时（开机后 Docker 没起来）先只听本机，过一会儿再看；有了就两边都听
func TestInstallScript_AppsStart(t *testing.T) {
	m := regexp.MustCompile(`(?s)<<'START'\n(.*?)START\n`).FindStringSubmatch(string(InstallScript()))
	if m == nil {
		t.Fatal("脚本里没有 start-apps.sh")
	}
	dir := t.TempDir()
	start, collector := filepath.Join(dir, "start-apps.sh"), filepath.Join(dir, "collector")
	for file, content := range map[string]string{start: m[1], collector: "#!/bin/sh\necho \"$@\"\n"} {
		if err := os.WriteFile(file, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for address, want := range map[string]string{"": "apps.yaml", "127.0.0.1": "apps-docker.yaml", "198.51.100.7": "apps.yaml"} {
		cmd := exec.Command("sh", start, collector)
		cmd.Env = append(os.Environ(), "APPS_DOCKER="+address)
		if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "--config="+filepath.Join(dir, want) {
			t.Errorf("网桥 %q：%s %v", address, out, err)
		}
	}
	unit := regexp.MustCompile(`(?s)Description=AtlHyper: takes what.*?\nUNIT\n`).FindString(string(InstallScript()))
	for _, line := range []string{"DynamicUser=yes", "CapabilityBoundingSet=\n", "MemoryMax=", "CPUQuota=", "Restart=always", "SuccessExitStatus=124", "docker.service"} {
		if !strings.Contains(unit, line) {
			t.Errorf("服务里没有 %s", line)
		}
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
	ours := []string{"/etc/systemd/system/atlhyper-machine-node-exporter.service", "/etc/systemd/system/atlhyper-machine-collector.service", "/etc/systemd/system/atlhyper-machine-docker.service", "/etc/systemd/system/atlhyper-machine-apps.service",
		"/opt/atlhyper-machine/bin/node_exporter", "/etc/atlhyper-machine/connection.env", "/var/lib/atlhyper-machine/x", "/var/lib/private/atlhyper-machine-apps/x", "/var/lib/atlhyper-machine-docker/x", "/var/lib/atlhyper-machine-runs/root/a.prom", "/usr/local/bin/atlhyper-run"}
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

// 根分区真的设备名：从挂载表里的编号认；认不出的照原样
func TestInstallScript_RootDevice(t *testing.T) {
	for name, tc := range map[string]struct{ awk, readlink, want string }{
		"认得出":    {"echo 8:1", "echo ../../devices/pci0000:00/block/sda/sda1", "/dev/sda1"},
		"没有这个编号": {"echo 0:35", "return 1", "/dev/root"},
		"读不到挂载表": {"return 1", "return 1", "/dev/root"},
	} {
		if said := runPart(t, string(InstallScript()), "awk() { "+tc.awk+"; }\nreadlink() { "+tc.readlink+"; }\nroot_device\n"); said != tc.want+"\n" {
			t.Errorf("%s：%q，要 %q", name, said, tc.want)
		}
	}
	job := scrapeJobs(t)[0]
	if !slices.ContainsFunc(job.MetricRelabel, func(r relabel) bool {
		return r.TargetLabel == "device" && r.Replacement == "${env:ROOT_DEVICE}" && relabelMatches(r, "/dev/root") && !relabelMatches(r, "/dev/sda1")
	}) {
		t.Errorf("没有把 /dev/root 换成真的：%+v", job.MetricRelabel)
	}
}
