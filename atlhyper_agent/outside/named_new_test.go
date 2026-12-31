package outside

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/machine"
)

func (m *fakeMaster) logsArrive(t *testing.T, wanted ...string) {
	t.Helper()
	eventually(t, 30*time.Second, func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, line := range wanted {
			if !slices.Contains(m.logs, line) {
				return fmt.Errorf("没有等到 %q：%q", line, m.logs)
			}
		}
		return nil
	})
}

// noLogs 到现在为止没有来过这几条，来了的也都只来了一次
func (m *fakeMaster) noLogs(t *testing.T, unwanted ...string) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, line := range m.logs {
		if slices.ContainsFunc(unwanted, func(part string) bool { return strings.Contains(line, part) }) || slices.Index(m.logs, line) != i {
			t.Errorf("不该来，或来了两次：%.80q", line)
		}
	}
}

func rotate(t *testing.T, file string) {
	t.Helper()
	if err := os.Rename(file, file+".1"); err != nil {
		t.Fatal(err)
	}
}

func filesIn(t *testing.T, names ...string) (dir string, files []string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		files = append(files, filepath.Join(dir, name))
	}
	return dir, files
}

// 已经在读别的文件之后新点名的：原来就有的内容不送，从点名那一刻起写的都送。轮转出来的新文件从头读；停着时写的照补
func TestRun_NewlyNamedFilesStartFromNow(t *testing.T) {
	dir, files := filesIn(t, "app.log", "big.log", "empty.log", "later.log", "short.log")
	app, big, empty, later, short := files[0], files[1], files[2], files[3], files[4]
	appendLine(t, app, "装好之前的")
	appendLine(t, big, strings.Repeat("原来就有的一行\n", 2000)+"原来的最后一行") // 比接收器认文件用的开头那一段长
	appendLine(t, short, "原来的短的")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff, Files: []string{app}})
	s := testSettings(t, m)
	allow(t, s, app)
	stop := start(t, s)
	m.reported(t, "file=ok "+app)
	appendLine(t, app, "第一条")
	m.logsArrive(t, "第一条")
	stop()

	// 网页上多点了几个、在机器上再跑了一次命令；app.log 换成了包着它的一条
	all := dir + "/app*.log"
	m.with(func(m *fakeMaster) {
		m.plan = machine.Plan{Revision: "r2", Logs: machine.LogsOff, Files: []string{big, empty, later, short, all}}
	})
	allow(t, s, big, empty, later, short, all)
	appendLine(t, app, "停着时写的")
	stop = start(t, s)
	m.reported(t, "revision=r2", "file=ok "+big, "file=ok "+empty, "file=missing "+later, "file=ok "+short, "file=ok "+all)
	time.Sleep(3 * time.Second) // 接收器一秒看一遍：真要从头读的话已经读了
	appendLine(t, big, "点名之后写的")
	appendLine(t, short, "短的点名之后写的")
	appendLine(t, empty, "空的里面的第一行")
	appendLine(t, later, "后来才有的第一行")
	appendLine(t, dir+"/app-2.log", "通配符下新来的第一行")
	m.logsArrive(t, "停着时写的", "点名之后写的", "短的点名之后写的", "空的里面的第一行", "后来才有的第一行", "通配符下新来的第一行")

	// 跑着时轮转，停着时轮转
	rotate(t, big)
	appendLine(t, big, "轮转出来的第一行")
	m.logsArrive(t, "轮转出来的第一行")
	stop()
	appendLine(t, empty, "空的停着时写的")
	rotate(t, later)
	appendLine(t, later, "停着时轮转出来的第一行")
	stop = start(t, s)
	m.logsArrive(t, "空的停着时写的", "停着时轮转出来的第一行")
	stop()
	m.noLogs(t, "装好之前的", "原来就有的一行", "原来的最后一行", "原来的短的")
}

// 点名时还没有、或还是空的，在 Agent 停着时才写进去：从头读
func TestRun_FirstWrittenWhileStopped(t *testing.T) {
	_, files := filesIn(t, "empty.log", "later.log")
	empty, later := files[0], files[1]
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff, Files: files})
	s := testSettings(t, m)
	allow(t, s, files...)
	stop := start(t, s)
	m.reported(t, "file=ok "+empty, "file=missing "+later)
	time.Sleep(3 * time.Second)
	stop()
	appendLine(t, empty, "空的里面的第一行")
	appendLine(t, later, "后来才有的第一行")
	start(t, s)
	m.logsArrive(t, "空的里面的第一行", "后来才有的第一行")
}

// 网页上去掉、又点名的（机器上早就准许了，不用再跑命令）：又点名那一刻起，中间写的不补。只剩它一个时也一样，
// 接收器还没有忘掉它读到哪了时也一样；一直在读的那一个，停着时写的照补
func TestRun_NamedAgain(t *testing.T) {
	for name, test := range map[string]struct {
		others []string
		atOnce bool
	}{"还在读别的": {others: []string{"other.log"}}, "只有它一个": {}, "接收器还没有忘": {others: []string{"other.log"}, atOnce: true}} {
		t.Run(name, func(t *testing.T) {
			_, files := filesIn(t, append([]string{"app.log"}, test.others...)...)
			app := files[0]
			for _, file := range files {
				appendLine(t, file, "装好之前的 "+filepath.Base(file))
			}
			named := func(revision string, files []string) machine.Plan {
				return machine.Plan{Revision: revision, Logs: machine.LogsOff, Files: files}
			}
			m := newFakeMaster(t, named("r1", files))
			s := testSettings(t, m)
			allow(t, s, files...)
			stop := start(t, s)
			m.reported(t, "file=ok "+app)
			appendLine(t, app, "第一条")
			m.logsArrive(t, "第一条")
			stop()

			m.with(func(m *fakeMaster) { m.plan = named("r2", files[1:]) })
			stop = start(t, s)
			m.reported(t, "revision=r2")
			if !test.atOnce { // 接收器手里开着的还会再读一轮，去掉之后一秒之内写的当场就送，不是又点名时补的：等它放手了再写
				time.Sleep(5 * time.Second)
				appendLine(t, app, "去掉之后写的，跑着时")
			}
			stop()
			appendLine(t, app, "去掉之后写的，停着时")

			again := named("r3", files)
			m.with(func(m *fakeMaster) { m.plan = again })
			if test.atOnce { // 问到了、记下了，还没有开始读就停了：起来就照它收，接收器没有再跑几轮的工夫
				(&Agent{settings: s, plan: again}).remember()
			}
			var wanted []string
			for _, file := range files[1:] {
				wanted = append(wanted, "停着时写的 "+filepath.Base(file))
				appendLine(t, file, wanted[len(wanted)-1])
			}
			start(t, s)
			m.reported(t, "revision=r3", "file=ok "+app)
			time.Sleep(3 * time.Second)
			appendLine(t, app, "又点名之后写的")
			m.logsArrive(t, append(wanted, "又点名之后写的")...)
			m.noLogs(t, "装好之前的", "去掉之后写的")
		})
	}
}
