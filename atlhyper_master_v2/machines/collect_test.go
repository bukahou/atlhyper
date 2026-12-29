package machines

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// 日志文件：绝对路径，* 只在目录下面用；读不完的、能把整块盘翻一遍的都不收
func TestCollect_Files(t *testing.T) {
	for f, want := range map[string]error{
		"/var/log/backup.log": nil, "/var/log/backup/*.log": nil, "/srv/*/logs/app.log": nil, "/home/app/日志/a b.log": nil, "/var/log/$x.log": nil,
		"var/log/a.log": ErrFilePath, "/var/log/../shadow": ErrFilePath, "/var//log/a": ErrFilePath, "/var/log/": ErrFilePath, "/": ErrFilePath, "/a.log": ErrFilePath,
		"/*/a.log": ErrFilePath, "/var/**/a.log": ErrFilePath, "/var/log/a\nfile=/etc/shadow": ErrFilePath, "/var/log/" + strings.Repeat("a", 250): ErrFilePath, "/var/log/\xff": ErrFilePath,
		"/dev/zero": ErrFileNotForLog, "/proc/kmsg": ErrFileNotForLog, "/sys/kernel/x": ErrFileNotForLog,
	} {
		_, wrong, err := Collect{Logs: LogsOff, Files: []string{f}}.normalize()
		if !errors.Is(err, want) || want == nil && err != nil || err != nil && wrong != strings.TrimSpace(f) {
			t.Errorf("%q：%v（%q），要 %v", f, err, wrong, want)
		}
	}
	got, _, err := Collect{Logs: LogsAll, Files: []string{" /var/log/a.log ", "", "/var/log/a.log", "/var/log/b.log"}}.normalize()
	if err != nil || !slices.Equal(got.Files, []string{"/var/log/a.log", "/var/log/b.log"}) {
		t.Errorf("空行、重复的：%q %v", got.Files, err)
	}
	var many []string
	for i := range maxFiles + 1 {
		many = append(many, fmt.Sprintf("/var/log/%d.log", i))
	}
	if _, _, err := (Collect{Logs: LogsAll, Files: many}).normalize(); !errors.Is(err, ErrTooManyFiles) {
		t.Errorf("太多：%v", err)
	}
	if _, _, err := (Collect{Logs: "debug"}).normalize(); !errors.Is(err, ErrLogLevel) {
		t.Errorf("认不得的级别：%v", err)
	}
}

// 改了收什么：机器上再跑一次命令之前是旧的；安装脚本送回来的只认要它收的那几条
func TestCollect_InstalledOrNot(t *testing.T) {
	repo := openMachineRepo(t)
	s := newService(t, repo)
	m, _, err := s.Add(t.Context(), "c1", "backup-01", false, Collect{Logs: LogsWarning, Docker: true, Files: []string{"/var/log/a.log", "/var/log/b c.log"}}, "alice")
	if err != nil {
		t.Fatal(err)
	}
	now := func() Machine { got, _ := s.Get(m.ID); return got }
	if now().Outdated() {
		t.Error("还没有装过的，不说要再跑一次")
	}
	plan := s.CollectPlan(now())
	if !strings.HasSuffix(plan, "\nlogs=warning\ndocker=true\nfile=/var/log/a.log\nfile=/var/log/b c.log\n") || !strings.HasPrefix(plan, "revision=") {
		t.Errorf("给脚本看的：%q", plan)
	}
	revision := strings.SplitN(plan, "\n", 2)[0]
	report := revision + "\ntimers=denied\ntimers=maybe\nlogs=ok\ndocker=ok\ndocker_logs=json-file\nfile=ok /var/log/a.log\nfile=denied /var/log/b c.log\nfile=ok /etc/shadow\nfile=fine /var/log/a.log\nlogs=<script>\nanything\n"
	if err := s.NoteInstalled(t.Context(), now(), report); err != nil {
		t.Fatal(err)
	}
	for when, s := range map[string]*Service{"当场": s, "重启之后": newService(t, repo)} {
		got, _ := s.Get(m.ID)
		in := got.Installed
		if got.Outdated() || in == nil || in.Timers != ReadDenied || in.Logs != ReadOK || in.Docker != ReadOK || in.DockerLogs != "json-file" || !slices.Equal(in.Files, []FileState{{"/var/log/a.log", ReadOK}, {"/var/log/b c.log", ReadDenied}}) || got.Collect.Logs != LogsWarning {
			t.Errorf("%s：%+v %+v", when, got, in)
		}
	}
	if _, err := s.SetCollect(t.Context(), m.ID, NothingMore()); err != nil || !now().Outdated() {
		t.Errorf("改了以后要再跑一次命令：%v", err)
	}
	for _, bad := range []string{"", "logs=ok\n", "revision=../x\n", "revision=" + strings.Repeat("a", 65) + "\n", revision + strings.Repeat("\nx", maxInstalledReport)} {
		if err := s.NoteInstalled(t.Context(), now(), bad); err == nil {
			t.Errorf("%.40q 也收下了", bad)
		}
	}
	// 加这一项之前登记的只收指标，没有什么要再跑一次的
	old := Machine{Collect: NothingMore(), LastSeenAt: time.Unix(1, 0)}
	if old.Outdated() {
		t.Error("以前登记的说成要再跑一次")
	}
	if old.Collect.Docker = true; !old.Outdated() {
		t.Error("以前登记的改了收什么，要再跑一次")
	}
}

// 选了却读不了的才算：没有装 Docker、文件还没有的不算；改过还没再跑一次命令的说的是旧的，不算
func TestUnreadableAndCollectsLogs(t *testing.T) {
	collect := Collect{Logs: LogsWarning, Docker: true, Files: []string{"/a"}}
	fresh := func(in Installed) *Installed { in.Revision = collect.revision(); return &in }
	for name, tc := range map[string]struct {
		in           *Installed
		unread, logs bool
	}{
		"还没有装过":           {nil, false, false},
		"都读得了":            {fresh(Installed{Timers: ReadOK, Logs: ReadOK, Docker: ReadOK, DockerLogs: "json-file", Files: []FileState{{"/a", ReadOK}}}), false, true},
		"没有 Docker、文件还没有": {fresh(Installed{Logs: ReadOK, Docker: ReadMissing, Files: []FileState{{"/a", ReadMissing}}}), false, true},
		"文件没有权限":          {fresh(Installed{Files: []FileState{{"/a", ReadDenied}}}), true, false},
		"定时器看不到":          {fresh(Installed{Timers: ReadDenied}), true, false},
		"没有 journalctl":   {fresh(Installed{Logs: ReadMissing}), true, false},
		"Docker 用不了":      {fresh(Installed{Docker: ReadDenied}), true, false},
		"容器的日志不写成文件":      {fresh(Installed{Docker: ReadOK, DockerLogs: "journald"}), true, false},
		"改过，还没有再跑一次命令":    {&Installed{Revision: "ab", Timers: ReadDenied}, false, false},
	} {
		m := Machine{Collect: collect, Installed: tc.in}
		if m.Unreadable() != tc.unread || m.CollectsLogs() != tc.logs {
			t.Errorf("%s：读不了 %v，收日志 %v", name, m.Unreadable(), m.CollectsLogs())
		}
	}
}
