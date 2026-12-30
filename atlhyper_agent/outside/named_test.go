package outside

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/namedfiles"
	"AtlHyper/model_v3/machine"
)

func appendLine(t *testing.T, file, line string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func allow(t *testing.T, s Settings, patterns ...string) {
	t.Helper()
	if err := os.WriteFile(s.NamedFiles, []byte(namedfiles.EncodeList(namedfiles.Draw(patterns))), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 主控要的里面，装的时候没有点名的不读、说要再跑一次；再跑过（名单上有了）才读。读来的写着原来的路径，轮转之后接着读
func TestRun_ReadsOnlyNamedFiles(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app, secret := filepath.Join(dir, "app.log"), filepath.Join(dir, "secret.env")
	appendLine(t, app, "装好之前的")
	appendLine(t, secret, "password=before")
	m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff, Files: []string{app, secret}})
	s := testSettings(t, m)
	allow(t, s, app)
	arrived := func(body, path string) {
		t.Helper()
		eventually(t, 30*time.Second, func() error {
			m.mu.Lock()
			defer m.mu.Unlock()
			if at := slices.Index(m.logs, body); at < 0 || m.paths[at] != path {
				return fmt.Errorf("没有等到 %q（来自 %s）：%q %q", body, path, m.logs, m.paths)
			}
			return nil
		})
	}

	stop := start(t, s)
	m.reported(t, "file=ok "+app, "file=not_allowed "+secret, "rerun=true")
	appendLine(t, app, "第一条")
	appendLine(t, secret, "password=leaked")
	arrived("第一条", app)
	if err := os.Rename(app, app+".1"); err != nil {
		t.Fatal(err)
	}
	appendLine(t, app, "轮转之后的")
	arrived("轮转之后的", app)
	stop()
	m.with(func(m *fakeMaster) {
		if want := []string{"第一条", "轮转之后的"}; !slices.Equal(m.logs, want) {
			t.Errorf("收到 %q，要 %q", m.logs, want)
		}
		m.logs, m.paths = nil, nil
	})

	// 名单没有了一阵（早先装的只换了程序，还没有再跑一次命令）：不读，读到哪了还记着
	if err := os.Remove(s.NamedFiles); err != nil {
		t.Fatal(err)
	}
	stop = start(t, s)
	m.reported(t, "file=not_allowed "+app)
	appendLine(t, app, "没有名单的时候")
	time.Sleep(6 * time.Second)
	stop()

	allow(t, s, app, secret)
	appendLine(t, app, "停着的时候")
	start(t, s)
	m.reported(t, "file=ok "+app, "file=ok "+secret, "rerun=false")
	arrived("没有名单的时候", app) // 补上名单以后接着读，中间的不丢
	arrived("停着的时候", app)
	appendLine(t, secret, "点过名之后的")
	arrived("点过名之后的", secret)
	m.with(func(m *fakeMaster) {
		if slices.Contains(m.logs, "第一条") {
			t.Errorf("读过的又来了一遍：%q", m.logs)
		}
	})
}

// 早先装的没有名单；名单读不懂的也一样：一个文件都不读，指标照送
func TestRun_WithoutAListReadsNoFile(t *testing.T) {
	for name, list := range map[string]string{"没有": "", "读不懂": "file=/a\n???\n"} {
		file := filepath.Join(t.TempDir(), "app.log")
		m := newFakeMaster(t, machine.Plan{Revision: "r1", Logs: machine.LogsOff, Files: []string{file}})
		s := testSettings(t, m)
		if list != "" {
			if err := os.WriteFile(s.NamedFiles, []byte(list), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		stop := start(t, s)
		m.reported(t, "file=not_allowed "+file, "rerun=true")
		appendLine(t, file, "不该读到")
		before := len(m.got("node_load1"))
		eventually(t, 20*time.Second, func() error {
			if got := len(m.got("node_load1")); got < before+4 {
				return fmt.Errorf("指标来了 %d 次", got)
			}
			return nil
		})
		stop()
		m.with(func(m *fakeMaster) {
			if len(m.logs) != 0 {
				t.Errorf("%s名单，读了 %q", name, m.logs)
			}
		})
	}
}

// 主控把请求转到别处去：不跟，那个地址一次都不去连
func TestMaster_DoesNotFollowRedirects(t *testing.T) {
	asked := 0
	inside := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
	defer inside.Close()
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, inside.URL+"/latest/meta-data", http.StatusTemporaryRedirect)
	}))
	defer outside.Close()
	m := newMaster(outside.URL, testToken)
	_, err := m.plan(context.Background())
	if err2 := m.report(context.Background(), "revision=r1\n"); err == nil || err2 == nil || asked != 0 {
		t.Errorf("%v %v，去连了 %d 次", err, err2, asked)
	}
}
