package machines

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_agent/replace"
)

// planRun 只跑安装脚本里「看要收的读不读得了」那一段：问主控、起临时服务的两处换成假的，别的照原样跑
type planRun struct {
	plan    string
	groups  string // 机器上有哪几个组
	withAdm string // 加上 adm 组之后，每条路径读不读得了
}

// permissions 照这一份「收什么」，脚本给服务哪几个组、哪一样特权
func (p planRun) permissions(t *testing.T, shell string) string {
	t.Helper()
	dir := t.TempDir()
	bin, work := filepath.Join(dir, "bin"), filepath.Join(dir, "work")
	for _, d := range []string{bin, work} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 假的 systemd-run 照原样跑；带着 adm 组的当成什么都读得了
	stub := `#!/bin/sh
while [ "$1" != /bin/sh ]; do case $1 in --property=SupplementaryGroups=adm) all=yes ;; esac; shift; done
if [ -n "$all" ]; then sed 's/.*/` + p.withAdm + `/'; else exec "$@"; fi
`
	if err := os.WriteFile(filepath.Join(bin, "systemd-run"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plan"), []byte(p.plan), 0o644); err != nil {
		t.Fatal(err)
	}
	script, found := strings.CutSuffix(string(InstallScript()), "\nmain \"$@\"\n")
	if !found {
		t.Fatal("安装脚本的最后一行换了写法")
	}
	script += `
work=` + work + ` to=http://192.0.2.10:8080
ask() { cat ` + dir + `/plan >"$2"; code=200; }
has_group() { case " ` + p.groups + ` " in *" $1 "*) return 0 ;; esac; return 1; }
read_plan
give_permissions
printf 'granted=%s groups=%s privilege=%s\n' "$granted" "$(echo $groups)" "$privilege"
`
	file := filepath.Join(dir, "script.sh")
	if err := os.WriteFile(file, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(shell, file)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// 没有选的什么都不给；只有选了 Docker 才有一样特权；adm 组只在它真的帮得上时给
func TestInstallScript_Permissions(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root 什么都读得到")
	}
	logs := t.TempDir()
	open, secret := filepath.Join(logs, "open x.log"), filepath.Join(logs, "secret.log")
	for file, mode := range map[string]os.FileMode{open: 0o644, secret: 0} {
		if err := os.WriteFile(file, nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	const all = "systemd-journal docker adm"
	for name, tc := range map[string]struct {
		planRun
		want string
	}{
		"只收指标，应用的也收": {planRun{plan: "revision=ab\nlogs=off\napps=true\n", groups: all}, "granted= groups= privilege="},
		"系统日志":       {planRun{plan: "revision=ab\nlogs=warning\n", groups: all}, "granted=journal groups=systemd-journal privilege="},
		"没有那个组":      {planRun{plan: "revision=ab\nlogs=all\ndocker=true\n"}, "granted= groups= privilege="},
		"Docker":     {planRun{plan: "revision=ab\nlogs=all\ndocker=true\nfile=" + secret + "\n", groups: all, withAdm: "yes"}, "granted=journal,docker groups=systemd-journal docker privilege=CAP_DAC_READ_SEARCH"},
		"文件谁都读得了":    {planRun{plan: "revision=ab\nlogs=off\nfile=" + open + "\n", groups: all, withAdm: "yes"}, "granted= groups= privilege="},
		"adm 组读得了":   {planRun{plan: "revision=ab\nlogs=off\nfile=" + open + "\nfile=" + logs + "/*.log\n", groups: all, withAdm: "yes"}, "granted= groups=adm privilege="},
		"adm 组也读不了":  {planRun{plan: "revision=ab\nlogs=off\nfile=" + secret + "\n", groups: all, withAdm: "no"}, "granted= groups= privilege="},
	} {
		for _, shell := range []string{"dash", "bash"} {
			if got := tc.permissions(t, shell); got != tc.want {
				t.Errorf("%s（%s）：%s，要 %s", name, shell, got, tc.want)
			}
		}
	}
}

// 服务怎么写：一个低权限的真用户，令牌只经 systemd 交过去，内存有上限；Docker 没有起来不等它
func TestInstallScript_Unit(t *testing.T) {
	script := string(InstallScript())
	unit := between(t, script, `cat >"$work/$AGENT_UNIT" <<UNIT`, "\nUNIT\n")
	for _, line := range []string{"ExecStart=$PROGRAMS/bin/atlhyper-agent machine", "User=$AGENT_USER\nDynamicUser=yes", "NoNewPrivileges=yes", "AmbientCapabilities=$privilege\nCapabilityBoundingSet=$privilege",
		"EnvironmentFile=$SETTINGS/connection.env", "Restart=always", "CPUQuota=100%",
		fmt.Sprintf("MemoryMax=%dM", machineconfig.ServiceMemoryMiB), fmt.Sprintf("Environment=GOMEMLIMIT=%dMiB", machineconfig.GoMemoryMiB),
		"StateDirectory=${STATE##*/} ${DOCKER_STATE##*/} ${APPS_STATE##*/}"} {
		if !strings.Contains(unit, "\n"+line+"\n") {
			t.Errorf("服务里没有 %s", line)
		}
	}
	if strings.Contains(unit, "docker.service") || strings.Contains(unit, "ATLHYPER_TOKEN") {
		t.Error("不能等 Docker，也不能把令牌写在谁都看得到的服务文件里")
	}
	for variable, dir := range map[string]string{"STATE": machineconfig.StateDir, "DOCKER_STATE": machineconfig.DockerStateDir, "APPS_STATE": machineconfig.AppsStateDir} {
		if !regexp.MustCompile(`(?m)^` + variable + `=` + dir + `( |$)`).MatchString(script) {
			t.Errorf("脚本与程序说的不是同一个目录：%s", dir)
		}
	}
	if !strings.Contains(between(t, script, "add_user() {", "\n}\n"), `useradd --system `) || !strings.Contains(between(t, script, "remove_everything() {", "\n}\n"), `userdel "$AGENT_USER"`) {
		t.Error("加了用户要有拿掉的那一步")
	}
}

// 换程序的那个服务是 root 的：没有网络、不给参数与环境变量，只有放程序的地方写得了；平时不跑，有请求、换到一半停过才起
func TestInstallScript_UpdateUnits(t *testing.T) {
	script := string(InstallScript())
	service := between(t, script, `cat >"$work/$UPDATE_UNIT" <<UNIT`, "\nUNIT\n")
	for _, line := range []string{"Type=oneshot", "ExecStart=$PROGRAMS/bin/atlhyper-agent replace", "NoNewPrivileges=yes", "ProtectSystem=strict", "ReadWritePaths=$PROGRAMS -$RUNTIME", "PrivateNetwork=yes", "RestrictAddressFamilies=AF_UNIX"} {
		if !strings.Contains(service, "\n"+line+"\n") && !strings.HasSuffix(service, "\n"+line) {
			t.Errorf("服务里没有 %s", line)
		}
	}
	for _, no := range []string{"Environment", "User=", "WantedBy"} {
		if strings.Contains(service, no) {
			t.Errorf("服务里不该有 %s", no)
		}
	}
	places := replace.Installed
	path := strings.NewReplacer("$RUNTIME", places.Runtime, "$PROGRAMS", places.Programs).Replace(between(t, script, `cat >"$work/$UPDATE_PATH" <<UNIT`, "\nUNIT\n"))
	for _, line := range []string{"PathExists=" + places.Request(), "PathExists=" + places.Trying(), "Unit=$UPDATE_UNIT"} {
		if !strings.Contains(path, "\n"+line+"\n") {
			t.Errorf("等着的那一个没有 %s：%s", line, path)
		}
	}
	for variable, want := range map[string]string{"PROGRAMS": places.Programs, "STATE": places.State, "RUNTIME": places.Runtime, "AGENT_UNIT": replace.AgentUnit} {
		if !regexp.MustCompile(`(?m)^` + variable + `=` + regexp.QuoteMeta(want) + `( |$)`).MatchString(script) {
			t.Errorf("脚本与程序说的不是同一个：%s", want)
		}
	}
	if places.Program() != places.Programs+"/bin/atlhyper-agent" {
		t.Errorf("程序在 %s", places.Program())
	}
}

// 不想从网页更新的：关掉以后不装那个服务，以后再更新也记得；要再打开得明说
func TestInstallScript_RemoteUpdatesCanBeTurnedOff(t *testing.T) {
	for name, tc := range map[string]struct{ before, args, want string }{
		"平常":     {"", "", "ready 2"},
		"关掉":     {"ATLHYPER_UPDATES=ready", "--no-remote-updates", "off 0"},
		"以前关掉过":  {"ATLHYPER_GRANTED=\nATLHYPER_UPDATES=off", "", "off 0"},
		"再打开":    {"ATLHYPER_UPDATES=off", "--remote-updates", "ready 2"},
		"早先的没有写": {"ATLHYPER_GRANTED=", "", "ready 2"},
	} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "agent.env"), []byte(tc.before+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		said := runPart(t, string(InstallScript()), "SETTINGS="+root+"\nwork=$(mktemp -d "+root+"/work.XXXX)\n: >\"$work/named-files\"\nplan() { :; }\ndocker_address() { :; }\ngranted='' to=x token=y\nparse_arguments "+tc.args+`
decide_updates
write_settings
write_update_units
echo "$(sed -n 's/^ATLHYPER_UPDATES=//p' "$work/settings/agent.env") $(ls "$work" | grep -c atlhyper-machine-update || true)"
`)
		if strings.TrimSpace(said) != tc.want {
			t.Errorf("%s：%q，要 %q", name, said, tc.want)
		}
	}
}

// 主控说的「收什么」写进设置里的只有指纹：多写几行、写别的字，都带不进那个服务的环境变量
func TestInstallScript_PlanCannotAddSettings(t *testing.T) {
	root := t.TempDir()
	const plan = "revision=ab12\nrevision=cd\\nATLHYPER_NAMED_FILES=/tmp/x\nrevision=ATLHYPER_NAMED_FILES=/tmp/x\nlogs=off\n"
	if err := os.WriteFile(filepath.Join(root, "plan"), []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	said := runPart(t, string(InstallScript()), "SETTINGS="+root+"\nwork=$(mktemp -d "+root+"/work.XXXX)\ncp "+root+"/plan \"$work/plan\"\n: >\"$work/named-files\"\ndocker_address() { :; }\ngranted='' to=x token=y updates=ready\nwrite_settings\ncat \"$work/settings/agent.env\"\n")
	if want := "ATLHYPER_GRANTED_FOR=ab12\nATLHYPER_GRANTED=\nATLHYPER_UPDATES=ready\n"; said != want {
		t.Errorf("写成了\n%s要\n%s", said, want)
	}
}

func between(t *testing.T, text, start, end string) string {
	t.Helper()
	_, rest, ok := strings.Cut(text, start)
	inside, _, closed := strings.Cut(rest, end)
	if !ok || !closed {
		t.Fatalf("没有找到 %q 到 %q", start, end)
	}
	return inside
}
