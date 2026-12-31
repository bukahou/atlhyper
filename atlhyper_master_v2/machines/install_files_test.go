package machines

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/machine"
)

// 准许读哪些文件：照主控这时说的，由程序写成名单，打出来给跑的人看，再放进只有 root 写得了的设置里；写不成就什么都不装
func TestInstallScript_WritesDownNamedFiles(t *testing.T) {
	const list = "file=/var/log/app/*.log\nreal=/data/app/*.log\nfile=/srv/current.log\nreal=/srv/current.log\nlink=/srv/days\n"
	for name, tc := range map[string]struct{ program, fresh, want string }{
		"装着的就是对的那一版": {"cat >\"$0.asked\"; printf '" + strings.ReplaceAll(list, "\n", `\n`) + "'", "", "/var/log/app/*.log\n  /srv/current.log\n    this is a link; read are files in /srv/days\n" + "kept\n" + list},
		"刚下载的":       {"exit 3", "cat >\"$0.asked\"; printf 'file=/new\\nreal=/new\\n'", "/new\nkept\nfile=/new\nreal=/new\n"},
		"没有点名":       {"cat >\"$0.asked\"", "", "kept\n"},
		"写不成":        {"echo broken >&2; exit 1", "", "cannot be written"},
	} {
		root := t.TempDir()
		for dir, content := range map[string]string{"programs/bin": tc.program, "work/new/bin": tc.fresh} {
			if content == "" {
				continue
			}
			if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, dir, "atlhyper-agent"), []byte("#!/bin/sh\n[ \"$1\" = named-files ] || exit 9\n"+content+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		said := runPart(t, string(InstallScript()), "PROGRAMS="+root+"/programs\nwork="+root+`/work
mkdir -p "$work"
rm -rf "$work/settings"
plan() { :; }
docker_address() { :; }
granted='' to=x token=y updates=off
printf '/var/log/app/*.log\n/srv/current.log\n' >"$work/files"
(named_files && write_settings && echo kept && cat "$work/settings/files") 2>&1 || true
`)
		if !strings.Contains(said, tc.want) || strings.Contains(said, "kept") == (name == "写不成") {
			t.Errorf("%s：\n%s\n要有\n%s", name, said, tc.want)
		}
		if asked, _ := os.ReadFile(filepath.Join(root, "programs/bin/atlhyper-agent.asked")); name == "没有点名" && string(asked) != "/var/log/app/*.log\n/srv/current.log\n" {
			t.Errorf("%s：给程序的是 %q", name, asked)
		}
	}
	main := between(t, string(InstallScript()), "\nmain() {\n", "\n}\n")
	order := []string{"read_plan", "get_program", "named_files", "write_settings", "put_in_place"}
	for i := 1; i < len(order); i++ {
		if at, before := strings.Index(main, "\n  "+order[i]+"\n"), strings.Index(main, "\n  "+order[i-1]+"\n"); before < 0 || at < before {
			t.Errorf("%s 要在 %s 后面", order[i], order[i-1])
		}
	}
}

// 机器说没有准许的那几个照样记下，页面才说得出来；不是要它收的路径不记
func TestParseInstalled_NotAllowed(t *testing.T) {
	wanted := Collect{Logs: LogsOff, Files: []string{"/srv/a.log"}}
	in, err := parseInstalled(machine.Report{Revision: "ab", Program: "v1", Rerun: true, Files: []FileState{{Path: "/srv/a.log", State: ReadNotAllowed}, {Path: "/etc/shadow", State: ReadNotAllowed}}}.Encode(), wanted, time.Now())
	if err != nil || len(in.Files) != 1 || in.Files[0] != (FileState{Path: "/srv/a.log", State: ReadNotAllowed}) {
		t.Fatalf("%+v %v", in, err)
	}
	in.Revision = wanted.revision()
	if m := (Machine{Collect: wanted, Installed: &in}); !m.Outdated() || m.CollectsLogs() || m.Unreadable() {
		t.Errorf("要再跑一次 %t，收着日志 %t，读不了 %t", m.Outdated(), m.CollectsLogs(), m.Unreadable())
	}
}

// 系统写着的不是 Linux 的：收不了的记成收不了，不算读不了、不叫人再跑命令；写得不像样的那几样当成没有写
func TestParseInstalled_OtherSystem(t *testing.T) {
	wanted := Collect{Logs: LogsWarning, Docker: true, Apps: true, Files: []string{"/srv/a.log"}}
	report := machine.Report{Revision: wanted.revision(), Program: "v1", Arch: "arm64", System: machine.SystemMac, Model: "Mac mini (Mac16,10),\n Apple M4", Timers: ReadUnsupported, Logs: ReadUnsupported, Docker: ReadUnsupported, Apps: ReadUnsupported,
		Files: []FileState{{Path: "/srv/a.log", State: ReadOK}}}
	in, err := parseInstalled(report.Encode(), wanted, time.Now())
	if err != nil || in.System != "darwin" || in.Model != "Mac mini (Mac16,10), Apple M4" || in.Timers != ReadUnsupported || in.Logs != ReadUnsupported || in.Docker != ReadUnsupported || in.Apps != ReadUnsupported {
		t.Fatalf("%+v %v", in, err)
	}
	if m := (Machine{Collect: wanted, Installed: &in}); m.Outdated() || m.Unreadable() || !m.CollectsLogs() {
		t.Errorf("要再跑一次 %t，读不了 %t，收着日志 %t", m.Outdated(), m.Unreadable(), m.CollectsLogs())
	}
	for _, line := range []string{"model=" + strings.Repeat("a", maxModel+1), "model=a\x1b[31m", "model=\xff"} {
		if in, err := parseInstalled("revision=ab\n"+line+"\n", wanted, time.Now()); err != nil || in.Model != "" {
			t.Errorf("%q 记成了 %q，%v", line, in.Model, err)
		}
	}
	if _, err := parseInstalled("revision=ab\nsystem=<script>\n", wanted, time.Now()); err == nil {
		t.Error("系统写得不像样的也收下了")
	}
	if in, err := parseInstalled("revision=ab\nsystem=\n", wanted, time.Now()); err != nil || in.System != "" {
		t.Errorf("没有写系统的 %+v %v", in, err)
	}
}
