package reinstall

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent/replace"
	"AtlHyper/common/agentrelease"
	"AtlHyper/model_v3/machine"
)

const installedAt = 1767088800

// tellScript 说得出自己是怎样被跑起来的，再照要求退出
const tellScript = `#!/bin/sh
{
  echo "args=$*"
  echo "script=$ATLHYPER_SCRIPT"
  echo "stdin=$(cat)"
  echo "file=$(ls -l "$0" | cut -c1-10)"
  echo "dir=$(ls -ld "$(dirname "$0")" | cut -c1-10)"
  echo "where=$(dirname "$(dirname "$0")")"
} >"$TOLD"
exit "${EXIT_WITH:-0}"
`

// scene 一台装过的机器与一个主控
type scene struct {
	r       *rerun
	key     ed25519.PrivateKey
	told    string
	said    bytes.Buffer
	mu      sync.Mutex
	asked   []string
	answers map[string][]byte // 地址 → 回什么；没有的回 404
}

func newScene(t *testing.T) *scene {
	t.Helper()
	private, public, err := agentrelease.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	s := &scene{told: filepath.Join(t.TempDir(), "told"), answers: map[string][]byte{}}
	if s.key, err = agentrelease.ParsePrivateKey(private); err != nil {
		t.Fatal(err)
	}
	keys, err := agentrelease.ParseKeys("ci " + public)
	if err != nil {
		t.Fatal(err)
	}
	master := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.asked = append(s.asked, r.URL.Path)
		if r.Header.Get("Authorization") != "" {
			t.Error("取脚本用不着令牌")
		}
		if answer, ok := s.answers[r.URL.Path]; ok {
			_, _ = w.Write(answer)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(master.Close)
	programs, settings := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(settings, "connection.env"), []byte("ATLHYPER_TO="+master.URL+"\nATLHYPER_TOKEN=atlm_secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.r = &rerun{programs: programs, connection: filepath.Join(settings, "connection.env"), keys: keys, built: time.Unix(installedAt, 0), root: true, stdin: strings.NewReader("typed"), stdout: &s.said, stderr: &s.said}
	t.Setenv("TOLD", s.told)
	return s
}

// give 主控给这一份脚本，说明说的是 described
func (s *scene) give(t *testing.T, script, described string, built int64) {
	t.Helper()
	about, err := agentrelease.DescribeScript("v2", time.Unix(built, 0), []byte(described)).SignedWith(s.key)
	if err != nil {
		t.Fatal(err)
	}
	s.answers["/machines/install.sh"], s.answers["/machines/install.sh.release"] = []byte(script), about.Encode()
}

func (s *scene) ran() string {
	content, _ := os.ReadFile(s.told)
	return string(content)
}

// 核对过的才跑：带着原来的设置（--update），放在别的用户进不去的地方，标准输入照旧接着；跑完收拾干净
func TestRun(t *testing.T) {
	for name, built := range map[string]int64{"更新的一版": installedAt + 60, "同一版：多点名一个文件时就是这样": installedAt} {
		s := newScene(t)
		s.give(t, tellScript, tellScript, built)
		code, err := s.r.run(context.Background(), []string{"--no-remote-updates"})
		if err != nil || code != 0 {
			t.Fatalf("%s：%d %v\n%s", name, code, err, &s.said)
		}
		if want := "args=--update --no-remote-updates\nscript=atlhyper-machine.sh\nstdin=typed\nfile=-rw-------\ndir=drwx------\nwhere=" + s.r.programs + "\n"; s.ran() != want {
			t.Errorf("%s：跑起来时是\n%s要\n%s", name, s.ran(), want)
		}
		if left, _ := os.ReadDir(s.r.programs); len(left) > 0 {
			t.Errorf("%s：没有收拾：%v", name, left)
		}
		if got := strings.Join(s.asked, " "); got != "/machines/install.sh.release /machines/install.sh" {
			t.Errorf("%s：问主控要了 %s", name, got)
		}
		if strings.Contains(s.said.String(), "atlm_secret") {
			t.Error("说出了令牌")
		}
	}
}

// 对不上的一律不跑，说清为什么，机器上什么都没有变
func TestRun_Refuses(t *testing.T) {
	const newer = installedAt + 60
	for name, tc := range map[string]struct {
		arrange func(t *testing.T, s *scene)
		says    string
	}{
		"脚本改过一个字": {func(t *testing.T, s *scene) {
			s.give(t, strings.Replace(tellScript, "args", "argz", 1), tellScript, newer)
		}, "not the one that was signed"},
		"脚本后面多了一截": {func(t *testing.T, s *scene) { s.give(t, tellScript+"id\n", tellScript, newer) }, "not the one that was signed"},
		"签名改过": {func(t *testing.T, s *scene) {
			s.give(t, tellScript, tellScript, newer)
			s.answers["/machines/install.sh.release"] = bytes.Replace(s.answers["/machines/install.sh.release"], []byte("version=v2"), []byte("version=v3"), 1)
		}, "not signed by the AtlHyper project"},
		"别人签的": {func(t *testing.T, s *scene) {
			_, s.key, _ = ed25519.GenerateKey(nil)
			s.give(t, tellScript, tellScript, newer)
		}, "not signed by the AtlHyper project"},
		"没有签名": {func(t *testing.T, s *scene) {
			s.give(t, tellScript, tellScript, newer)
			s.answers["/machines/install.sh.release"] = agentrelease.DescribeScript("v2", time.Unix(newer, 0), []byte(tellScript)).Encode()
		}, "has no signature"},
		"拿程序的发布说明冒充": {func(t *testing.T, s *scene) {
			about := agentrelease.DescribeScript("v2", time.Unix(newer, 0), []byte(tellScript))
			program, err := agentrelease.Release{Version: "v2", OS: "linux", Arch: "amd64", Built: about.Built, Size: about.Size, SHA256: about.SHA256}.SignedWith(s.key)
			if err != nil {
				t.Fatal(err)
			}
			s.answers["/machines/install.sh"], s.answers["/machines/install.sh.release"] = []byte(tellScript), program.Encode()
		}, "cannot be understood"},
		"比装着的旧":   {func(t *testing.T, s *scene) { s.give(t, tellScript, tellScript, installedAt-1) }, "older than the program on this machine"},
		"主控没有给说明": {func(t *testing.T, s *scene) { s.answers["/machines/install.sh"] = []byte(tellScript) }, "does not have a signed script"},
		"主控说有说明，却没有脚本": {func(t *testing.T, s *scene) {
			s.give(t, tellScript, tellScript, newer)
			delete(s.answers, "/machines/install.sh")
		}, "404"},
		"说不出自己是什么时候的": {func(t *testing.T, s *scene) {
			s.give(t, tellScript, tellScript, newer)
			s.r.built = time.Time{}
		}, "built locally"},
		"连不上主控": {func(t *testing.T, s *scene) {
			s.give(t, tellScript, tellScript, newer)
			if err := os.WriteFile(s.r.connection, []byte("ATLHYPER_TO=http://127.0.0.1:1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "cannot be reached"},
		"没有装过": {func(t *testing.T, s *scene) {
			s.give(t, tellScript, tellScript, newer)
			_ = os.Remove(s.r.connection)
		}, "nothing of it is installed"},
		"不是 root": {func(t *testing.T, s *scene) {
			s.give(t, tellScript, tellScript, newer)
			s.r.root = false
		}, "root is needed"},
	} {
		s := newScene(t)
		tc.arrange(t, s)
		_, err := s.r.run(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s：说的是 %v，要有 %q", name, err, tc.says)
		}
		if s.ran() != "" {
			t.Errorf("%s：跑了", name)
		}
		if left, _ := os.ReadDir(s.r.programs); len(left) > 0 {
			t.Errorf("%s：留下了 %v", name, left)
		}
	}
}

// 只认得准许、不准许从网页更新这两样：别的地址、别的令牌、拿掉，都不经这条命令
func TestRun_TakesOnlyTwoOptions(t *testing.T) {
	for _, args := range [][]string{{"--to", "https://example.com"}, {"--remove"}, {"--token"}, {"--remote-updates", "x"}, {""}} {
		s := newScene(t)
		s.give(t, tellScript, tellScript, installedAt)
		if _, err := s.r.run(context.Background(), args); err == nil || s.ran() != "" || len(s.asked) > 0 {
			t.Errorf("%q：%v %v", args, err, s.asked)
		}
	}
}

// 脚本自己没有成的，退出码照样交出去
func TestRun_PassesTheExitCodeOn(t *testing.T) {
	s := newScene(t)
	s.give(t, tellScript, tellScript, installedAt)
	t.Setenv("EXIT_WITH", "7")
	t.Setenv("ATLHYPER_SCRIPT", "") // 外面写着的不算：空的话脚本会去主控换一份
	if code, err := s.r.run(context.Background(), nil); err != nil || code != 7 || !strings.Contains(s.ran(), "script=atlhyper-machine.sh\n") {
		t.Errorf("%d %v\n%s", code, err, s.ran())
	}
}

// 叫停时脚本自己收拾（它的 trap），这边等它收拾完
func TestRun_Stopped(t *testing.T) {
	s := newScene(t)
	const waits = "#!/bin/sh\ntrap 'echo cleaned >\"$TOLD\"; exit 130' INT TERM\necho started\nn=0; while [ $n -lt 100 ]; do sleep 0.1; n=$((n + 1)); done\n"
	s.give(t, waits, waits, installedAt)
	ctx, stop := context.WithCancel(context.Background())
	s.r.stdout = writer(func(p []byte) {
		if strings.Contains(string(p), "started") {
			stop()
		}
	})
	if code, _ := s.r.run(ctx, nil); code != 130 || s.ran() != "cleaned\n" {
		t.Errorf("退出码 %d，脚本留下 %q", code, s.ran())
	}
}

type writer func(p []byte)

func (w writer) Write(p []byte) (int, error) { w(p); return len(p), nil }

// 地址写成别的样子的不去连；大得离谱的脚本不收
func TestRun_AddressAndSize(t *testing.T) {
	s := newScene(t)
	s.give(t, tellScript, tellScript, installedAt)
	if err := os.WriteFile(s.r.connection, []byte("ATLHYPER_TO=file:///etc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.r.run(context.Background(), nil); err == nil || s.ran() != "" {
		t.Errorf("%v", err)
	}
	s = newScene(t)
	s.give(t, tellScript, tellScript, installedAt)
	s.answers["/machines/install.sh"] = append([]byte(tellScript), bytes.Repeat([]byte("#"), agentrelease.MaxScript)...)
	if _, err := s.r.run(context.Background(), nil); err == nil || s.ran() != "" {
		t.Errorf("%v", err)
	}
}

// 页面给的命令里的程序、这里读的设置，就是安装脚本放的那两处；Mac 那一段没有改过这两样
func TestPlaces_MatchTheInstaller(t *testing.T) {
	if want := "sudo " + replace.Installed.Program() + " update"; machine.RerunCommand != want {
		t.Errorf("给的命令是 %q，要 %q", machine.RerunCommand, want)
	}
	script, err := os.ReadFile("../../atlhyper_master_v2/machines/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	mac, err := os.ReadFile("../../atlhyper_master_v2/machines/install-mac.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"\nPROGRAMS=" + replace.Installed.Programs + "\n", "\nSETTINGS=" + filepath.Dir(connectionFile) + "\n", "$SETTINGS/connection.env", "\nscript=${ATLHYPER_SCRIPT:-$0} "} {
		if !strings.Contains(string(script), line) {
			t.Errorf("安装脚本里没有 %q", line)
		}
	}
	if strings.Contains(string(mac), "\nPROGRAMS=") || strings.Contains(string(mac), "\nSETTINGS=") || replace.InstalledOnMac.Programs != replace.Installed.Programs {
		t.Error("Mac 上放在别的地方了")
	}
}
