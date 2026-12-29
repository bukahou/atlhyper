package machines

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// planRun 只跑安装脚本里「看要收的读不读得了」那一段：问主控、起临时服务的两处换成假的，别的照原样跑
type planRun struct {
	plan   string
	groups string            // 这台机器上有哪几个组
	stubs  map[string]string // 假的命令 → 内容
	lacks  string            // 没有的那个命令
}

func (p planRun) run(t *testing.T, shell string) (states []string, said string) {
	t.Helper()
	dir := t.TempDir()
	bin, work := filepath.Join(dir, "bin"), filepath.Join(dir, "work")
	for _, d := range []string{bin, work} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p.stubs["systemd-run"] = `while [ "$1" != /bin/sh ]; do case $1 in --property=SupplementaryGroups=*) export AS_GROUPS="${1##*=}" ;; esac; shift; done; exec "$@"`
	for name, content := range p.stubs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+content+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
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
command() { if [ "$2" = "` + p.lacks + `" ]; then return 1; fi; builtin_command "$@"; }
builtin_command() { type "$2" >/dev/null 2>&1; }
curl() { :; }
read_plan
printf -- '---\nlogs=%s groups=%s|%s docker=%s watch=%s driver=%s\n' "$logs_state" "$journal_groups" "$file_groups" "$docker_state" "$watch_docker" "$docker_logs"
cat "$work/file-states"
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
	said, rest, _ := strings.Cut(string(out), "---\n")
	return strings.Split(strings.TrimRight(rest, "\n"), "\n"), said
}

// 各样读不读得了，按采集器将来的那个用户说；说不清的不当成读得了，也不拖着装不上
func TestInstallScript_WhatCanBeRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root 什么都读得到")
	}
	logs := t.TempDir()
	write := func(name string, mode os.FileMode) string {
		file := filepath.Join(logs, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, mode); err != nil {
			t.Fatal(err)
		}
		return file
	}
	open, secret := write("open.log", 0o644), write("secret.log", 0)
	write("mixed/a.log", 0o644)
	write("mixed/b c.log", 0)
	write("spaces in/x.log", 0o644)
	files := []string{open, secret, logs + "/mixed/*.log", logs + "/spaces in/*.log", logs + "/later/*.log", logs + "/mixed"}
	want := []string{"file=ok " + files[0], "file=denied " + files[1], "file=denied " + files[2], "file=ok " + files[3], "file=missing " + files[4], "file=missing " + files[5]}
	docker := func(root, driver string) string {
		return `case $3 in *RootDir*) echo ` + root + ` ;; *) echo ` + driver + ` ;; esac`
	}
	root := filepath.Join(t.TempDir(), "docker")
	if err := os.MkdirAll(root+"/containers", 0o755); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		planRun
		want []string
		says string
	}{
		"只收指标": {planRun{plan: "revision=ab\nlogs=off\n", stubs: map[string]string{}}, []string{"logs= groups=| docker= watch= driver="}, ""},
		"都要，都读得了": {planRun{plan: "revision=ab\nlogs=warning\ndocker=true\n", groups: "systemd-journal docker", stubs: map[string]string{"journalctl": `[ "$AS_GROUPS" = systemd-journal ]`, "docker": docker(root, "json-file")}},
			[]string{"logs=ok groups=systemd-journal| docker=ok watch=yes driver=json-file"}, "warnings and above"},
		"系统日志那个组也读不了":   {planRun{plan: "revision=ab\nlogs=all\n", groups: "systemd-journal", stubs: map[string]string{"journalctl": "exit 1"}}, []string{"logs=denied groups=| docker= watch= driver="}, "not collected"},
		"没有 journalctl": {planRun{plan: "revision=ab\nlogs=all\n", groups: "systemd-journal", lacks: "journalctl", stubs: map[string]string{}}, []string{"logs=missing groups=| docker= watch= driver="}, "no journalctl"},
		"Docker 没有在跑":   {planRun{plan: "revision=ab\nlogs=off\ndocker=true\n", groups: "docker", stubs: map[string]string{"docker": "exit 1"}}, []string{"logs= groups=| docker=missing watch= driver="}, "Docker is not running"},
		"没有 docker 组":   {planRun{plan: "revision=ab\nlogs=off\ndocker=true\n", stubs: map[string]string{"docker": docker(root, "json-file")}}, []string{"logs= groups=| docker=denied watch= driver="}, "no group docker"},
		"容器的日志不写成文件":    {planRun{plan: "revision=ab\nlogs=off\ndocker=true\n", groups: "docker", stubs: map[string]string{"docker": docker(root, "journald")}}, []string{"logs= groups=| docker=ok watch=yes driver=journald"}, `hands them to "journald"`},
		"点名的文件":         {planRun{plan: "revision=ab\nlogs=off\nfile=" + strings.Join(files, "\nfile=") + "\n", stubs: map[string]string{}}, append([]string{"logs= groups=| docker= watch= driver="}, want...), "Not allowed to read " + secret},
	} {
		for _, shell := range []string{"dash", "bash"} {
			got, said := tc.run(t, shell)
			if !slices.Equal(got, tc.want) || !strings.Contains(said, tc.says) {
				t.Errorf("%s（%s）：\n%s\n要\n%s\n说的是 %s", name, shell, strings.Join(got, "\n"), strings.Join(tc.want, "\n"), said)
			}
		}
	}
}
