package machines

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// atlhyper-run 在各种 sh 里都要一样：Debian 系是 dash，RHEL 系是 bash，有的机器是 busybox
var shells = [][]string{{"dash"}, {"bash"}, {"busybox", "sh"}}

// noted 一次试跑：记录放在临时目录里
type noted struct {
	t     *testing.T
	shell []string
	path  string // atlhyper-run 在哪
	notes string // 记录的目录
	own   string // 其中属于现在这个用户的
}

func eachShell(t *testing.T, run func(t *testing.T, n *noted)) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range shells {
		if _, err := exec.LookPath(shell[0]); err != nil {
			t.Logf("没有 %s，跳过", shell[0])
			continue
		}
		t.Run(shell[0], func(t *testing.T) {
			dir := t.TempDir()
			n := &noted{t: t, shell: shell, path: filepath.Join(dir, "atlhyper-run"), notes: filepath.Join(dir, "runs")}
			n.own = filepath.Join(n.notes, me.Username)
			script := strings.Replace(string(runCommand), "_ar_notes=/var/lib/atlhyper-machine-runs ", "_ar_notes="+n.notes+" ", 1)
			if script == string(runCommand) {
				t.Fatal("脚本里放记录的目录换了写法")
			}
			for _, err := range []error{os.MkdirAll(n.own, 0o755), os.WriteFile(n.path, []byte(script), 0o755)} {
				if err != nil {
					t.Fatal(err)
				}
			}
			run(t, n)
		})
	}
}

func (n *noted) command(args ...string) *exec.Cmd {
	list := append(append(append([]string{}, n.shell[1:]...), n.path), args...)
	return exec.Command(n.shell[0], list...)
}

// run 跑一次，给出标准输出、标准错误、退出码
func (n *noted) run(stdin string, args ...string) (stdout, stderr string, code int) {
	n.t.Helper()
	cmd := n.command(args...)
	var out, errs bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &out, &errs
	err := cmd.Run()
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		n.t.Fatal(err)
	}
	return out.String(), errs.String(), cmd.ProcessState.ExitCode()
}

// metric 记下的一个数；没有时 ok 为假
func (n *noted) metric(script, file, name string) (value int64, ok bool) {
	n.t.Helper()
	content, err := os.ReadFile(filepath.Join(n.own, script+"."+file+".prom"))
	if err != nil {
		return 0, false
	}
	me := filepath.Base(n.own)
	m := regexp.MustCompile(`(?m)^atlhyper_script_` + name + `\{script="` + regexp.QuoteMeta(script) + `",user="` + regexp.QuoteMeta(me) + `"\} (-?\d+)$`).FindSubmatch(content)
	if m == nil {
		n.t.Fatalf("%s 里没有 %s：\n%s", file, name, content)
	}
	value, err = strconv.ParseInt(string(m[1]), 10, 64)
	if err != nil {
		n.t.Fatal(err)
	}
	return value, true
}

func (n *noted) exitCode(script string) int64 {
	n.t.Helper()
	code, ok := n.metric(script, "finished", "run_exit_code")
	if !ok {
		n.t.Fatalf("%s 没有跑完的记录", script)
	}
	return code
}

// 输入、输出、参数、环境、目录、umask 都与不加它时一样，退出码原样返回；记下的与真的一样
func TestAtlhyperRun_SameAsWithoutIt(t *testing.T) {
	eachShell(t, func(t *testing.T, n *noted) {
		began := time.Now().Unix()
		// 名字与脚本自己用的变量一样的环境变量也不能被它改掉
		probe := `cat; printf '%s|' "$@"; echo "$file $code $script $user $own $labels $PATH"; pwd; umask; echo problem >&2; exit 7`
		direct := exec.Command("sh", "-c", probe, "x", "a b", "", "*", "--")
		wrapped := n.command("night ly/../report", "--", "sh", "-c", probe, "x", "a b", "", "*", "--")
		var results [2]string
		for i, cmd := range []*exec.Cmd{direct, wrapped} {
			var out, errs bytes.Buffer
			cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader("in\nput"), &out, &errs
			cmd.Env = []string{"PATH=" + os.Getenv("PATH") + ":/opt/own", "file=1", "code=2", "script=3", "user=4", "own=5", "labels=6"}
			cmd.Dir = "/usr"
			_ = cmd.Run()
			results[i] = out.String() + "\n---\n" + errs.String() + "\n---\n" + strconv.Itoa(cmd.ProcessState.ExitCode())
		}
		if results[0] != results[1] || !strings.HasSuffix(results[0], "7") {
			t.Errorf("直接跑：\n%s\n加上它：\n%s", results[0], results[1])
		}
		files, _ := filepath.Glob(filepath.Join(n.own, "*"))
		if len(files) != 2 || !strings.HasPrefix(filepath.Base(files[0]), "night_ly_.._report-") {
			t.Fatalf("记录：%q", files)
		}
		script := strings.TrimSuffix(filepath.Base(files[0]), ".finished.prom")
		start, _ := n.metric(script, "finished", "run_start_timestamp_seconds")
		started, _ := n.metric(script, "started", "started_timestamp_seconds")
		end, _ := n.metric(script, "finished", "finished_timestamp_seconds")
		took, _ := n.metric(script, "finished", "run_duration_seconds")
		if n.exitCode(script) != 7 || start != started || start < began || end < start || took < 0 || took > 2 {
			t.Errorf("开始 %d（%d），结束 %d，用了 %d", start, started, end, took)
		}
		for _, file := range files {
			if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o644 {
				t.Errorf("%s 要别的用户读得到、改不了：%v %v", file, info.Mode(), err)
			}
		}
	})
}

// 它自己记不了的时候，脚本照样跑，输出里也不多一个字
func TestAtlhyperRun_NotesCannotBeWritten(t *testing.T) {
	eachShell(t, func(t *testing.T, n *noted) {
		check := func(when string) {
			t.Helper()
			if out, errs, code := n.run("in", "backup", "--", "sh", "-c", "cat; exit 3"); out != "in" || errs != "" || code != 3 {
				t.Errorf("%s：%q %q %d", when, out, errs, code)
			}
		}
		if os.Getuid() != 0 { // root 什么都写得进去
			if err := os.Chmod(n.own, 0o555); err != nil {
				t.Fatal(err)
			}
			check("目录不让写")
			_ = os.Chmod(n.own, 0o755)
		}
		if err := os.Remove(n.own); err != nil {
			t.Fatal(err)
		}
		check("没有给这个用户的目录")
		if err := os.Remove(n.notes); err != nil {
			t.Fatal(err)
		}
		check("已经从这台机器拿掉了")
		cmd := n.command("backup", "--", "/bin/sh", "-c", "echo ran")
		cmd.Env = []string{"PATH=/nowhere"}
		if out, err := cmd.CombinedOutput(); string(out) != "ran\n" || err != nil {
			t.Errorf("PATH 里什么都没有：%q %v", out, err)
		}
	})
}

// 名字与写法不成样子的几种
func TestAtlhyperRun_OddCalls(t *testing.T) {
	eachShell(t, func(t *testing.T, n *noted) {
		script := filepath.Join(t.TempDir(), "job.sh")
		if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"ran $MODE\"\nexit 5\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		for what, tc := range map[string]struct {
			args []string
			name string
			out  string
		}{
			"照说明书写":      {[]string{"backup", "--", script}, "backup", "ran \n"},
			"忘了 --":      {[]string{"backup2", script}, "backup2", "ran \n"},
			"忘了名字":       {[]string{"--", script}, "job.sh", "ran \n"},
			"名字和 -- 都忘了": {[]string{script}, "job.sh", "ran \n"},
			"名字是空的":      {[]string{"", "--", script}, "job.sh", "ran \n"},
			"前面有赋值":      {[]string{"backup3", "--", "MODE=full", script}, "backup3", "ran full\n"},
			"两个点":        {[]string{"..", "--", script}, "..", "ran \n"},
		} {
			_ = os.RemoveAll(filepath.Join(n.own, "job.sh.finished.prom"))
			if out, errs, code := n.run("", tc.args...); out != tc.out || errs != "" || code != 5 || n.exitCode(tc.name) != 5 {
				t.Errorf("%s：%q %q %d，要 %q", what, out, errs, code, tc.out)
			}
		}
		// 引号、换行、很长、不是英文：记得下来，几个互相不混
		before, _ := filepath.Glob(filepath.Join(n.own, "*.finished.prom"))
		odd := []string{"a\"b", "a\nb", "a\\b", "备份", "报表", strings.Repeat("x", 300), strings.Repeat("x", 301), "a/../../b", "$(reboot)"}
		for _, name := range odd {
			if out, errs, code := n.run("", name, "--", script); out != "ran \n" || errs != "" || code != 5 {
				t.Errorf("%q：%q %q %d", name, out, errs, code)
			}
		}
		after, _ := filepath.Glob(filepath.Join(n.own, "*.finished.prom"))
		if len(after)-len(before) != len(odd) {
			t.Errorf("%d 个名字，记下 %d 个：%q", len(odd), len(after)-len(before), after)
		}
		for _, file := range after {
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if !regexp.MustCompile(`^(?:# TYPE atlhyper_script_\w+ gauge\natlhyper_script_\w+\{script="[A-Za-z0-9._-]{1,72}",user="[A-Za-z0-9._-]+"\} \d+\n){4}$`).Match(content) {
				t.Errorf("node_exporter 读不懂 %s：\n%s", file, content)
			}
		}
		for what, args := range map[string][]string{"什么都没给": nil, "只有名字": {"backup"}, "名字后面没有命令": {"backup", "--"}} {
			if _, errs, code := n.run("", args...); code != 64 || !strings.Contains(errs, "atlhyper-run <name> -- <command>") {
				t.Errorf("%s：%q %d", what, errs, code)
			}
		}
		if _, errs, code := n.run("", "gone", "--", "/no/such/command"); code != 127 || errs == "" || n.exitCode("gone") != 127 {
			t.Errorf("命令不存在：%q %d", errs, code)
		}
		if leftovers, _ := filepath.Glob(filepath.Join(n.own, "*.[0-9]*")); len(leftovers) > 0 {
			t.Errorf("写到一半的留了下来：%q", leftovers)
		}
	})
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("没等到：%s", what)
		}
	}
}

// 有人结束它：脚本跟着结束，记下是怎么没的；脚本自己处理了信号的，按它自己的退出码
func TestAtlhyperRun_Killed(t *testing.T) {
	eachShell(t, func(t *testing.T, n *noted) {
		for name, tc := range map[string]struct {
			script string
			signal func(wrapper, child int) error
			want   int
		}{
			"结束它":    {"echo $$; exec sleep 30", func(w, _ int) error { return syscall.Kill(w, syscall.SIGTERM) }, 143},
			"中断它":    {"echo $$; exec sleep 30", func(w, _ int) error { return syscall.Kill(w, syscall.SIGINT) }, 143},
			"脚本自己收拾": {"sleep 30 >/dev/null 2>&1 & trap 'kill $!; exit 9' HUP; echo $$; wait", func(w, _ int) error { return syscall.Kill(w, syscall.SIGHUP) }, 9},
			"内存不够被杀": {"echo $$; exec sleep 30", func(_, c int) error { return syscall.Kill(c, syscall.SIGKILL) }, 137},
		} {
			cmd := n.command("job", "--", "sh", "-c", tc.script)
			var out safeBuffer
			cmd.Stdout = &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, "脚本起来", func() bool { return strings.HasSuffix(out.String(), "\n") })
			child, _ := strconv.Atoi(strings.TrimSpace(out.String()))
			time.Sleep(50 * time.Millisecond) // 等它自己的 trap 装好
			if err := tc.signal(cmd.Process.Pid, child); err != nil {
				t.Fatal(err)
			}
			_ = cmd.Wait()
			if got := cmd.ProcessState.ExitCode(); got != tc.want || n.exitCode("job") != int64(tc.want) {
				t.Errorf("%s：退出码 %d，记下 %d，要 %d", name, got, n.exitCode("job"), tc.want)
			}
			if err := syscall.Kill(child, 0); err == nil {
				t.Errorf("%s：脚本还在跑", name)
				_ = syscall.Kill(child, syscall.SIGKILL)
			}
		}
	})
}

// 转告之后命令马上就结束了、还没来得及再等它：退出码仍是命令自己的，不是信号的号。
// 让转告慢一拍，命令就一定先结束
func TestAtlhyperRun_EndsAtOnceWhenKilled(t *testing.T) {
	eachShell(t, func(t *testing.T, n *noted) {
		script, err := os.ReadFile(n.path)
		if err != nil {
			t.Fatal(err)
		}
		slow := strings.Replace(string(script), `2>/dev/null" "$_ar_signal"`, `2>/dev/null; sleep 0.2" "$_ar_signal"`, 1)
		if slow == string(script) {
			t.Fatal("脚本里转告信号的那一句换了写法")
		}
		if err := os.WriteFile(n.path, []byte(slow), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := n.command("job", "--", "sh", "-c", "trap 'kill $!; exit 9' HUP; sleep 30 >/dev/null 2>&1 & echo $$; wait")
		var out safeBuffer
		cmd.Stdout = &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "脚本起来", func() bool { return strings.HasSuffix(out.String(), "\n") })
		time.Sleep(50 * time.Millisecond) // 等它自己的 trap 装好
		if err := cmd.Process.Signal(syscall.SIGHUP); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Wait()
		if got := cmd.ProcessState.ExitCode(); got != 9 || n.exitCode("job") != 9 {
			t.Errorf("退出码 %d，记下 %d，要 9", got, n.exitCode("job"))
		}
	})
}

// 在终端里手工试：输入送得到脚本，Ctrl-C 按不加它时一样结束脚本，也记得下来
func TestAtlhyperRun_Terminal(t *testing.T) {
	if _, err := exec.LookPath("script"); err != nil {
		t.Skip("没有 script，造不出终端")
	}
	eachShell(t, func(t *testing.T, n *noted) {
		cmd := exec.Command("script", "--quiet", "--return", "--command", strings.Join(n.command("job", "--", "/usr/bin/sed", "-u", "s/^/got:/").Args, " "), "/dev/null")
		var out safeBuffer
		cmd.Stdout = &out
		keys, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(keys, "hello\n")
		waitUntil(t, "脚本收到输入", func() bool { return strings.Contains(out.String(), "got:hello") })
		_, _ = io.WriteString(keys, "\x03")
		_ = cmd.Wait()
		if n.exitCode("job") != 130 || cmd.ProcessState.ExitCode() != 130 {
			t.Errorf("记下 %d，退出码 %d：%q", n.exitCode("job"), cmd.ProcessState.ExitCode(), out.String())
		}
	})
}

// 上一次还没跑完、下一次又开始了：各自跑各自的，最后跑完的那一次是最近的结果
func TestAtlhyperRun_Overlapping(t *testing.T) {
	eachShell(t, func(t *testing.T, n *noted) {
		fifo := filepath.Join(t.TempDir(), "go")
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Fatal(err)
		}
		slow := n.command("job", "--", "sh", "-c", "read x <"+fifo+"; exit 4")
		if err := slow.Start(); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "第一次开始", func() bool { _, ok := n.metric("job", "started", "started_timestamp_seconds"); return ok })
		first, _ := n.metric("job", "started", "started_timestamp_seconds")
		time.Sleep(1100 * time.Millisecond)
		if _, _, code := n.run("", "job", "--", "true"); code != 0 || n.exitCode("job") != 0 {
			t.Errorf("第二次：%d", code)
		}
		if last, _ := n.metric("job", "started", "started_timestamp_seconds"); last <= first {
			t.Errorf("最近一次开始还是 %d", last)
		}
		if err := os.WriteFile(fifo, []byte("x\n"), 0); err != nil {
			t.Fatal(err)
		}
		_ = slow.Wait()
		if start, _ := n.metric("job", "finished", "run_start_timestamp_seconds"); start != first || n.exitCode("job") != 4 {
			t.Errorf("最后跑完的是第一次（%d），记下 %d、退出码 %d", first, start, n.exitCode("job"))
		}
	})
}

// 调用的人开着的描述符（常见的是 flock 的锁）原样给到脚本，一个不少、一个不多
func TestAtlhyperRun_KeepsOpenFiles(t *testing.T) {
	eachShell(t, func(t *testing.T, n *noted) {
		list := `for f in 3 4 5 6 7 8 9; do if (eval ": <&$f") 2>/dev/null; then printf $f; fi; done`
		for _, open := range []string{"", "9>/dev/null", "9>/dev/null 8>/dev/null 3</dev/null", "3>/dev/null 4>/dev/null 5>/dev/null 6>/dev/null 7>/dev/null 8>/dev/null 9>/dev/null"} {
			var got [2]string
			for i, prefix := range []string{"", strings.Join(append(append([]string{}, n.shell...), n.path, "job", "--"), " ") + " "} {
				out, err := exec.Command("bash", "-c", "{ "+prefix+"dash -c '"+list+"'; } "+open).CombinedOutput()
				if err != nil {
					t.Fatalf("%v %s", err, out)
				}
				got[i] = string(out)
			}
			if got[0] != got[1] {
				t.Errorf("%q：直接跑开着 %q，加上它 %q", open, got[0], got[1])
			}
		}
	})
}

// safeBuffer 一边写一边读得
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
