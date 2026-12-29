package machines

import (
	"bufio"
	"errors"
	"slices"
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
	if out.Revision == "" {
		return out, errReport
	}
	return out, nil
}

// Outdated 「收什么」改过之后那台机器上还没有再跑一次命令
func (m Machine) Outdated() bool {
	if m.Installed == nil {
		return !m.LastSeenAt.IsZero() && m.Collect.anything()
	}
	return m.Installed.Revision != m.Collect.revision()
}
