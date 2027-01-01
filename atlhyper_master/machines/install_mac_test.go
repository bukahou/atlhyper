package machines

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/atlhyper_agent/replace"
	"AtlHyper/model_v3/machine"
)

// 安装脚本在 Mac 上走的那一段。这里没有 Mac：换掉只有它有的几条命令，别的照原样跑；真的装一遍在 tools/realmac

// fakeMac 一台假的 Mac：东西都落在 root 下面，用户与 launchd 上的登记各记成一个文件
type fakeMac struct {
	t      *testing.T
	root   string
	master *httptest.Server
	batch  atomic.Int64 // 主控收到过几批：服务起来以后才变
	// stubs 另外换掉的
	stubs string
}

const macToken = "atlm_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// macCommands 只有 Mac 有的命令，与写法不一样的几条。dscl 的每一样属性是一个文件
const macCommands = `
uname() { case $1 in -s) echo Darwin ;; *) echo arm64 ;; esac; }
`
const macStubs = `
note() { echo "$*" >>"$FAKE/asked"; }
id() { case $* in -u) echo 0 ;; "-u "*) cat "$FAKE/ds/Users/$2/UniqueID" ;; *) [ -e "$FAKE/ds/Users/$1/UniqueID" ] ;; esac; }
sysctl() { cat "$FAKE/arm64"; }
sw_vers() { cat "$FAKE/version"; }
dscacheutil() { :; }
dscl() {
  shift
  verb=$1 record=$FAKE/ds${2:-}
  case $verb in
    -list) for one in "$record"/*; do [ ! -e "$one/$3" ] || echo "${one##*/}   $(cat "$one/$3")"; done ;;
    -read) [ -e "$record/$3" ] || return 56; echo "$3: $(cat "$record/$3")" ;;
    -create) mkdir -p "$record"; [ $# -lt 4 ] || printf '%s\n' "$4" >"$record/$3" ;;
    -delete) [ ! -e "$FAKE/keep-users" ] || { echo "delete status: eDSPermissionError"; return 40; }; rm -r "$record" ;;
  esac
}
chown() { note "chown $*"; }
chmod() { note "chmod $*"; case " $* " in *" -N "*) ;; *) command chmod "$@" ;; esac; }
pkill() { note "pkill $*"; rm -f "$FAKE/running"; }
pgrep() { case "$*" in "-u _atlhyper -x atlhyper-agent" | -f*) [ -e "$FAKE/running" ] ;; esac; } # 只按用户找的，系统替它起的也在里面，一直有
sleep() { :; }
launchctl() {
  note "launchctl $*"
  case $1 in
    bootout) rm "$FAKE/jobs/${2#system/}" 2>/dev/null && [ "${2#system/}" != atlhyper-machine-agent ] || rm -f "$FAKE/running" ;;
    bootstrap)
      job=$(basename "$3" .plist)
      [ ! -e "$FAKE/disabled" ] || { echo "Bootstrap failed: 5: Input/output error" >&2; return 5; }
      cp "$3" "$FAKE/jobs/$job"
      [ "$job" = atlhyper-machine-agent ] || return 0
      : >"$FAKE/running"
      cp "$FAKE/report" "$RUNTIME/report"
      curl -s "$to/started" ;;
    enable) rm -f "$FAKE/disabled" ;;
  esac
}
`

func newFakeMac(t *testing.T) *fakeMac {
	t.Helper()
	m := &fakeMac{t: t, root: t.TempDir()}
	m.write("fake/arm64", "1\n")
	m.write("fake/version", "26.6.2\n")
	m.write("fake/report", machine.Report{Revision: "ab", Program: "4.1.0", System: machine.SystemMac, Timers: ReadUnsupported, Logs: ReadUnsupported, Docker: ReadUnsupported, Apps: ReadUnsupported,
		Files: []FileState{{Path: "/srv/app.log", State: ReadOK}, {Path: "/Users/alice/Documents/x.log", State: ReadDenied}}}.Encode())
	for name, number := range map[string]string{"root": "0", "alice": "501", "_other": "499"} {
		m.write("fake/ds/Users/"+name+"/UniqueID", number+"\n")
	}
	m.write("fake/ds/Groups/_another/PrimaryGroupID", "498\n")
	for _, dir := range []string{"fake/jobs", "etc", "var/db", "var/log", "Library/LaunchDaemons", "opt"} {
		if err := os.MkdirAll(filepath.Join(m.root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	program := packed(t, "#!/bin/sh\ncase $1 in version) echo 4.1.0 ;; named-files) sed 's/^/file=/' ;; esac\n")
	m.master = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/ingest/") && r.Header.Get("Authorization") != "Bearer "+macToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/started":
			m.batch.Add(1)
		case "/ingest/v1/status":
			fmt.Fprintf(w, "machine=mac-1\nstation=true\nreceived=%d\n", m.batch.Load())
		case "/ingest/v1/plan":
			fmt.Fprint(w, "revision=ab\nlogs=warning\ndocker=true\napps=true\nfile=/srv/app.log\n")
		case "/machines/atlhyper-agent-darwin-arm64.gz":
			_, _ = w.Write(program)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(m.master.Close)
	sum := sha256.Sum256(program)
	script := string(installScript("4.1.0", "mac-1234567", map[machine.Platform]string{onMac: hex.EncodeToString(sum[:])}))
	script = regexp.MustCompile(`(?m)^([A-Z]+=)(/opt|/etc|/var|/Library)/`).ReplaceAllString(script, "${1}"+m.root+"${2}/")
	script = strings.NewReplacer("/private/var/folders", m.root+"/var/folders", "/Library/Logs/", m.root+"/Library/Logs/").Replace(script)
	m.write("script.sh", script)
	return m
}

func packed(t *testing.T, content string) []byte {
	t.Helper()
	var out bytes.Buffer
	zip := gzip.NewWriter(&out)
	if _, err := io.WriteString(zip, content); errors.Join(err, zip.Close()) != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func (m *fakeMac) write(file, content string) {
	m.t.Helper()
	file = filepath.Join(m.root, file)
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(content), 0o644)); err != nil {
		m.t.Fatal(err)
	}
}

func (m *fakeMac) read(file string) string {
	content, err := os.ReadFile(filepath.Join(m.root, file))
	if err != nil {
		return "没有：" + err.Error()
	}
	return string(content)
}

// run 整个脚本照原样跑一遍，只换掉那几条命令
func (m *fakeMac) run(shell string, args ...string) (string, error) {
	m.t.Helper()
	script, found := strings.CutSuffix(m.read("script.sh"), "\nmain \"$@\"\n")
	if !found {
		m.t.Fatal("安装脚本的最后一行换了写法")
	}
	file := filepath.Join(m.root, "run.sh")
	if err := os.WriteFile(file, []byte(macCommands+script+"\nFAKE="+m.root+"/fake\n"+macStubs+m.stubs+"\nmain \"$@\"\n"), 0o644); err != nil {
		m.t.Fatal(err)
	}
	cmd := exec.Command(shell, append([]string{file}, args...)...)
	cmd.Env = append(os.Environ(), "ATLHYPER_SCRIPT=atlhyper-machine.sh")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// left root 下面除了假的那几样还有什么
func (m *fakeMac) left() (files []string) {
	m.t.Helper()
	for _, dir := range []string{"etc", "opt", "var", "Library", "fake/jobs", "fake/ds/Users/_atlhyper", "fake/ds/Groups/_atlhyper"} {
		_ = filepath.WalkDir(filepath.Join(m.root, dir), func(path string, d os.DirEntry, err error) error {
			if file := strings.TrimPrefix(path, m.root); err == nil && (!d.IsDir() || strings.Contains(file, "atlhyper")) {
				files = append(files, file)
			}
			return nil
		})
	}
	return files
}

// 同一条命令装上、再装一次、更新、拿掉：令牌只在一个文件里，两个服务各是谁在跑，拿掉以后什么都不剩
func TestInstallScript_OnAMac(t *testing.T) {
	for _, shell := range []string{"dash", "bash"} {
		m := newFakeMac(t)
		command := []string{"--to", m.master.URL, "--token", macToken}
		said, err := m.run(shell, command...)
		if err != nil {
			t.Fatalf("%s：%v\n%s", shell, err, said)
		}
		for _, sentence := range []string{`"mac-1" is sending its metrics`, "This is a Mac: ", "Collecting /srv/app.log.", "Not allowed to read /Users/alice/Documents/x.log.", "Full Disk Access", "added to what runs in the background", "atlhyper-machine.sh --remove"} {
			if !strings.Contains(said, sentence) {
				t.Errorf("%s：没有说 %q\n%s", shell, sentence, said)
			}
		}
		for _, no := range []string{macToken, "systemd", "Docker", "Debian"} {
			if strings.Contains(said, no) {
				t.Errorf("%s：说了 %q\n%s", shell, no, said)
			}
		}
		if got := m.read("etc/atlhyper-machine/connection.env"); got != "ATLHYPER_TO="+m.master.URL+"\nATLHYPER_TOKEN="+macToken+"\n" {
			t.Errorf("%s：地址与令牌那一份 %q", shell, got)
		}
		if got := m.read("etc/atlhyper-machine/agent.env"); got != "ATLHYPER_GRANTED_FOR=ab\nATLHYPER_GRANTED=\nATLHYPER_UPDATES=ready\n" {
			t.Errorf("%s：别的设置 %q", shell, got)
		}
		if got := m.read("etc/atlhyper-machine/files"); got != "file=/srv/app.log\n" {
			t.Errorf("%s：名单 %q", shell, got)
		}
		for _, file := range m.left() {
			if strings.HasSuffix(file, "connection.env") {
				continue
			}
			if content := m.read(file); strings.Contains(content, macToken) {
				t.Errorf("%s：%s 里也有令牌", shell, file)
			}
		}
		if info, err := os.Stat(filepath.Join(m.root, "etc/atlhyper-machine/connection.env")); err != nil || info.Mode().Perm() != 0o640 {
			t.Errorf("%s：令牌那一份 %v %v", shell, info, err)
		}
		if n := m.read("fake/ds/Users/_atlhyper/UniqueID"); n != "497\n" { // 499、498 有人用了
			t.Errorf("%s：用户的编号 %q", shell, n)
		}
		if m.read("fake/ds/Users/_atlhyper/UserShell") != "/usr/bin/false\n" || m.read("fake/ds/Users/_atlhyper/Password") != "*\n" || m.read("fake/ds/Users/_atlhyper/IsHidden") != "1\n" || m.read("fake/ds/Groups/_atlhyper/PrimaryGroupID") != "497\n" {
			t.Errorf("%s：那个用户登录得了", shell)
		}
		asked := m.read("fake/asked")
		if !regexp.MustCompile(`(?m)^chown root:_atlhyper \S+/settings/connection\.env$`).MatchString(asked) {
			t.Errorf("%s：令牌那一份不是 root 与那个组的：%s", shell, asked)
		}
		for line := range strings.Lines(asked) { // 里面的东西是那个服务放的：它可以放一个指到 root 的文件的硬链接
			if strings.HasPrefix(line, "chown -R") && (strings.Contains(line, "/var/db/") || strings.Contains(line, "/var/log/")) {
				t.Errorf("%s：把那个服务放的东西一起换了主人：%s", shell, line)
			}
			if strings.HasPrefix(line, "launchctl print") || strings.HasPrefix(line, "launchctl list") {
				t.Errorf("%s：靠 %s", shell, line)
			}
		}

		if got := m.read("opt/atlhyper-machine/versions"); !strings.HasPrefix(got, "atlhyper-agent mac-1234567 arm64 ") {
			t.Errorf("%s：记着装的是 %q", shell, got)
		}
		m.write("var/db/atlhyper-machine/not-sent-yet", "x")
		m.write("var/db/atlhyper-machine-run/healthy", "4.1.0\n")
		m.write("opt/atlhyper-machine/trying", "x")
		if said, err = m.run(shell, "--update", "--no-remote-updates"); err != nil || !strings.Contains(said, "already the right one") || !strings.Contains(said, "turned off on this machine") {
			t.Errorf("%s：更新：%v\n%s", shell, err, said)
		}
		if m.read("var/db/atlhyper-machine/not-sent-yet") != "x" {
			t.Errorf("%s：没有送完的丢了", shell)
		}
		left := m.left()
		for _, gone := range []string{"/var/db/atlhyper-machine-run/healthy", "/opt/atlhyper-machine/trying", "/Library/LaunchDaemons/atlhyper-machine-update.plist", "/fake/jobs/atlhyper-machine-update"} {
			if slices.Contains(left, gone) {
				t.Errorf("%s：还留着 %s", shell, gone)
			}
		}
		if !slices.Contains(left, "/fake/jobs/atlhyper-machine-agent") {
			t.Errorf("%s：没有再起来：%q", shell, left)
		}

		m.write("Library/Logs/DiagnosticReports/atlhyper-agent-1.ips", "x")
		if said, err = m.run(shell, "--remove"); err != nil || !strings.Contains(said, "Removed the AtlHyper Agent") {
			t.Errorf("%s：拿掉：%v\n%s", shell, err, said)
		}
		if left := m.left(); len(left) > 0 {
			t.Errorf("%s：还留着 %q", shell, left)
		}
		if !strings.Contains(m.read("fake/asked"), "launchctl bootout user/497\n") {
			t.Errorf("%s：系统替那个用户起的还在跑", shell)
		}
		if said, err = m.run(shell, "--remove"); err != nil || !strings.Contains(said, "Nothing of it is installed") {
			t.Errorf("%s：再拿掉一次：%v\n%s", shell, err, said)
		}
	}
}

// 装不了的说清楚就停，这台机器上什么都没有动
func TestInstallScript_MacsItCannotUse(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(m *fakeMac)
		says   string
	}{
		"Intel 的":   {func(m *fakeMac) { m.write("fake/arm64", "") }, "Intel processor"},
		"太老的":       {func(m *fakeMac) { m.write("fake/version", "12.7.6\n") }, "macOS 12.7.6 is too old; 13 or newer"},
		"主控没有带它用的":  {func(m *fakeMac) { m.stubs = "AGENT_SHA256_arm64=\n" }, "this AtlHyper has no program for Macs"},
		"空闲不够":      {func(m *fakeMac) { m.stubs = "df() { echo; echo '/dev/disk3s5 1 1 1048576 1% 1 1 1% /'; }\n" }, "1024 MB free"},
		"不让加用户":     {func(m *fakeMac) { m.stubs = "dscl() { echo 'eDSPermissionError' >&2; return 40; }\n" }, "cannot be made"},
		"程序在这里跑不起来": {func(m *fakeMac) { m.stubs = "gzip() { echo 'exit 1'; }\n" }, "does not run on this machine"},
	} {
		m := newFakeMac(t)
		tc.change(m)
		said, err := m.run("dash", "--to", m.master.URL, "--token", macToken)
		if name == "空闲不够" { // 1024 够 800：这里看的是读得对不对，换成要得更多
			m.stubs += "NEEDED_MB=2000\n"
			said, err = m.run("dash", "--to", m.master.URL, "--token", macToken)
		}
		if name != "空闲不够" && err == nil || !strings.Contains(said, "Not installed: ") || !strings.Contains(said, tc.says) {
			t.Errorf("%s：%v\n%s", name, err, said)
		}
		if name == "空闲不够" {
			_, _ = m.run("dash", "--remove")
		}
		if left := m.left(); len(left) > 0 {
			t.Errorf("%s：留下了 %q", name, left)
		}
	}
}

// 让人在系统设置里关掉过的，叫 launchd 再打开；一直起不来的说清去哪里看
func TestInstallScript_LaunchdRefuses(t *testing.T) {
	m := newFakeMac(t)
	m.write("fake/disabled", "")
	if said, err := m.run("dash", "--to", m.master.URL, "--token", macToken); err != nil || !strings.Contains(m.read("fake/asked"), "launchctl enable system/atlhyper-machine-agent\n") {
		t.Errorf("%v\n%s", err, said)
	}
	m.write("fake/disabled", "")
	m.stubs = "rm() { case \" $* \" in *disabled*) ;; *) command rm \"$@\" ;; esac; }\n"
	if said, err := m.run("dash", "--update"); err == nil || !strings.Contains(said, "launchd does not start atlhyper-machine-agent") || !strings.Contains(said, "Login Items") {
		t.Errorf("%v\n%s", err, said)
	}
}

// macOS 不让删用户时，别的都拿掉了，说清还剩什么、去哪里点；不装成拿干净了
func TestInstallScript_MacKeepsTheUser(t *testing.T) {
	m := newFakeMac(t)
	if said, err := m.run("dash", "--to", m.master.URL, "--token", macToken); err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	m.write("fake/keep-users", "")
	said, err := m.run("dash", "--remove")
	if err == nil || !strings.Contains(said, "except for the user _atlhyper") || !strings.Contains(said, "eDSPermissionError") || !strings.Contains(said, "Full Disk Access") {
		t.Errorf("%v\n%s", err, said)
	}
	for _, file := range m.left() {
		if !strings.HasPrefix(file, "/fake/ds/") {
			t.Errorf("还留着 %s", file)
		}
	}
	if err := os.Remove(filepath.Join(m.root, "fake/keep-users")); err != nil {
		t.Fatal(err)
	}
	if said, err = m.run("dash", "--remove"); err != nil || len(m.left()) > 0 {
		t.Errorf("让删了以后再跑一次：%v %q\n%s", err, m.left(), said)
	}
}

// 脚本写的两个服务：平时跑着的那个不是 root，令牌不在里面；换程序的那个平时不跑，隔半分钟看一次。说的地方与程序里的一样
func TestInstallScript_MacServices(t *testing.T) {
	script := string(InstallScript())
	places := replace.InstalledOnMac
	for variable, want := range map[string]string{"STATE": places.State, "RUNTIME": places.Runtime, "PROGRAMS": places.Programs, "AGENT_JOB": replace.AgentJob, "AGENT_USER": replace.AgentMacUser} {
		if !regexp.MustCompile(`(?m)^` + variable + `=` + regexp.QuoteMeta(want) + `( |$)`).MatchString(script) {
			t.Errorf("脚本与程序说的不是同一个 %s：%s", variable, want)
		}
	}
	m := newFakeMac(t)
	if said, err := m.run("dash", "--to", m.master.URL, "--token", macToken); err != nil {
		t.Fatalf("%v\n%s", err, said)
	}
	inRoot := func(text string) string { return strings.ReplaceAll(text, m.root, "") }
	agent, update := readPlist(t, inRoot(m.read("fake/jobs/atlhyper-machine-agent"))), readPlist(t, inRoot(m.read("fake/jobs/atlhyper-machine-update")))
	memory := "GOMEMLIMIT " + fmt.Sprintf("%dMiB", machineconfig.GoMemoryMiB)
	for key, want := range map[string]string{"Label": replace.AgentJob, "ProgramArguments": places.Program() + " machine", "UserName": replace.AgentMacUser, "GroupName": replace.AgentMacUser, "RunAtLoad": "true", "KeepAlive": "true",
		"Nice": "10", "EnvironmentVariables": memory, "StandardErrorPath": "/var/log/atlhyper-machine/agent.log"} {
		if agent[key] != want {
			t.Errorf("平时跑着的那个：%s 是 %q，要 %q", key, agent[key], want)
		}
	}
	look := "/bin/sh -c [ -e " + places.Request() + " ] || [ -e " + places.Trying() + " ] || exit 0; exec " + places.Program() + " replace"
	for key, want := range map[string]string{"ProgramArguments": look, "RunAtLoad": "true", "StartInterval": "30", "UserName": "", "KeepAlive": "", "EnvironmentVariables": memory} {
		if update[key] != want {
			t.Errorf("换程序的那个：%s 是 %q，要 %q", key, update[key], want)
		}
	}
}

// readPlist 一层的 .plist：键 → 值；数组、字典里的几个值用空格连着
func readPlist(t *testing.T, content string) map[string]string {
	t.Helper()
	out, d := map[string]string{}, xml.NewDecoder(strings.NewReader(content))
	key, depth, text := "", 0, ""
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("不是 XML：%v\n%s", err, content)
		}
		switch token := token.(type) {
		case xml.StartElement:
			depth, text = depth+1, ""
			if token.Name.Local == "true" {
				text = "true"
			}
		case xml.CharData:
			text += string(token)
		case xml.EndElement:
			switch name := token.Name.Local; {
			case name == "key" && depth == 3:
				key = text
			case name != "dict" && name != "array" && name != "plist":
				out[key] = strings.TrimSpace(out[key] + " " + text)
			}
			depth, text = depth-1, ""
		}
	}
}

// 主控刚重启、Station 还没有接上：说一声在等什么，等到了接着装；一直没有才说没有接上
func TestInstallScript_WaitsForTheStation(t *testing.T) {
	for name, tc := range map[string]struct{ after, want string }{
		"过一会儿有了": {"30", "This machine is \"a\" there."},
		"一直没有":   {"1000", "is not taking in data"},
	} {
		said := runPart(t, string(InstallScript()), "asked=0 to=https://atlhyper.example.com work="+t.TempDir()+`
sleep() { :; }
ask() { asked=$((asked + 1)); code=200; station=false; [ $asked -lt `+tc.after+` ] || station=true; printf 'machine=a\nstation=%s\n' $station >"$2"; }
(check_connection; echo "问了 $asked 次") 2>&1 || true
`)
		if strings.Count(said, "waiting up to two minutes") != 1 || !strings.Contains(said, tc.want) {
			t.Errorf("%s：\n%s", name, said)
		}
	}
}
