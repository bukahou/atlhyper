package machines

import (
	"bufio"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ReadState 一样要收的，装的时候那台机器上读不读得了
type ReadState string

const (
	ReadOK      ReadState = "ok"
	ReadMissing ReadState = "missing" // 没有这个文件；没有 journalctl、没有 Docker
	ReadDenied  ReadState = "denied"  // 有，但采集器的用户没有权限
)

// Installed 那台机器上装的是什么：安装脚本装完之后送回来的
type Installed struct {
	Revision string      `json:"revision"` // 照哪一份「收什么」装的（Collect.revision）
	At       time.Time   `json:"at"`
	Timers   ReadState   `json:"timers,omitempty"` // systemd 定时器；那时读指标的程序还没有答的为空
	Logs     ReadState   `json:"logs,omitempty"`   // 没有要收的为空
	Docker   ReadState   `json:"docker,omitempty"` // 同上
	Files    []FileState `json:"files,omitempty"`
	// DockerLogs Docker 把容器的日志写成什么；不是 json-file 的读不了
	DockerLogs string `json:"dockerLogs,omitempty"`
	// Apps 收应用数据的口开了没有；没有选的为空。开在本机的哪两个端口，与容器里连得到的地址（Docker 的网桥，没有 Docker 为空）
	Apps       ReadState `json:"apps,omitempty"`
	AppsHTTP   int       `json:"appsHttp,omitempty"`
	AppsGRPC   int       `json:"appsGrpc,omitempty"`
	AppsDocker string    `json:"appsDocker,omitempty"`
}

// FileState 一条日志文件的路径
type FileState struct {
	Path  string    `json:"path"`
	State ReadState `json:"state"`
}

// maxInstalledReport 安装脚本送回来的最多多大
const maxInstalledReport = 16 << 10

var errReport = errors.New("安装脚本送回来的读不懂")

// parseInstalled 一行一个「键=值」。那台机器上写的，可以是任何东西：只认知道的键与值，路径只认要它收的那几条
func parseInstalled(text string, wanted Collect, now time.Time) (Installed, error) {
	out := Installed{At: now.UTC().Truncate(time.Second)}
	if len(text) > maxInstalledReport {
		return out, errReport
	}
	lines := bufio.NewScanner(strings.NewReader(text))
	for lines.Scan() {
		key, value, _ := strings.Cut(lines.Text(), "=")
		state := ReadState(value)
		known := state == ReadOK || state == ReadMissing || state == ReadDenied
		switch key {
		case "revision":
			if len(value) > 64 || strings.ContainsFunc(value, func(r rune) bool { return !strings.ContainsRune("0123456789abcdef", r) }) {
				return out, errReport
			}
			out.Revision = value
		case "timers":
			if known {
				out.Timers = state
			}
		case "logs":
			if known {
				out.Logs = state
			}
		case "docker":
			if known {
				out.Docker = state
			}
		case "apps":
			if known {
				out.Apps = state
			}
		case "apps_http", "apps_grpc":
			port, err := strconv.Atoi(value)
			if err != nil || port < 1 || port > 65535 {
				return out, errReport
			}
			if key == "apps_http" {
				out.AppsHTTP = port
			} else {
				out.AppsGRPC = port
			}
		case "apps_docker":
			if ip, err := netip.ParseAddr(value); err == nil && ip.IsPrivate() {
				out.AppsDocker = ip.String()
			}
		case "docker_logs":
			if len(value) <= 32 && !strings.ContainsFunc(value, func(r rune) bool { return r != '-' && (r < 'a' || r > 'z') }) {
				out.DockerLogs = value
			}
		case "file":
			word, file, _ := strings.Cut(value, " ")
			state = ReadState(word)
			if (state == ReadOK || state == ReadMissing || state == ReadDenied) && slices.Contains(wanted.Files, file) && !slices.ContainsFunc(out.Files, func(f FileState) bool { return f.Path == file }) {
				out.Files = append(out.Files, FileState{Path: file, State: state})
			}
		}
	}
	if out.Revision == "" || out.Apps == ReadOK && (out.AppsHTTP == 0 || out.AppsGRPC == 0) {
		return out, errReport
	}
	return out, nil
}

// InstalledByOlder 数据来着，却从来没有报过装的是什么：是最早那一版装的，上面没有脚本、容器、日志这几样
func (m Machine) InstalledByOlder() bool { return m.Installed == nil && !m.LastSeenAt.IsZero() }

// Outdated 那台机器上要再跑一次命令：「收什么」改过了，或是最早那一版装的
func (m Machine) Outdated() bool {
	return m.InstalledByOlder() || m.Installed != nil && m.Installed.Revision != m.Collect.revision()
}

// DockerWritesFiles Docker 把容器的日志写成文件的那一种；别的读不了
const DockerWritesFiles = "json-file"

// Unreadable 选了要收的里面有读不了的：没有权限，或 Docker 不把日志写成文件。那时还没有的文件、没有装 Docker 的不算
func (m Machine) Unreadable() bool {
	in := m.Installed
	if in == nil || m.Outdated() {
		return false
	}
	return in.Timers == ReadDenied || in.Docker == ReadDenied || in.Logs == ReadDenied || in.Logs == ReadMissing || in.Docker == ReadOK && in.DockerLogs != DockerWritesFiles ||
		slices.ContainsFunc(in.Files, func(f FileState) bool { return f.State == ReadDenied })
}

// CollectsLogs 装着的那一份收日志：系统日志、文件，或容器的
func (m Machine) CollectsLogs() bool {
	in := m.Installed
	return in != nil && (in.Logs == ReadOK || in.Docker == ReadOK && in.DockerLogs == DockerWritesFiles || slices.ContainsFunc(in.Files, func(f FileState) bool { return f.State == ReadOK }))
}
