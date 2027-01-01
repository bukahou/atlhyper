package machines

import (
	"bufio"
	"errors"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"AtlHyper/model_v3/machine"
)

// 一样要收的，那台机器上读不读得了
const (
	ReadOK      = machine.ReadOK
	ReadMissing = machine.ReadMissing
	ReadDenied  = machine.ReadDenied
	// ReadNotAllowed 只有点名的文件有
	ReadNotAllowed = machine.ReadNotAllowed
	// ReadUnsupported 那台机器的系统上收不了
	ReadUnsupported = machine.ReadUnsupported
)

type (
	ReadState = machine.ReadState
	FileState = machine.FileState
)

// Installed 那台机器上装的是什么、现在怎样（machine.Report）：Agent 自己报的；早先的装法由安装脚本装完之后送回来一次
type Installed struct {
	Revision string `json:"revision"` // 照哪一份「收什么」（Collect.revision）
	// Program 装着的 Agent 是哪一版；早先那种装法（几个官方程序、几个服务）的为空
	Program string `json:"program,omitempty"`
	Arch    string `json:"arch,omitempty"`
	// System 不是 Linux 的才有（machine.SystemMac）；Model 是哪一款
	System string `json:"system,omitempty"`
	Model  string `json:"model,omitempty"`
	// Built 那一版的时刻（秒数）；说不出的为 0。Updater 能不能从网页更新；没有写的是装的时候还没有这一样
	Built   int64           `json:"built,omitempty"`
	Updater machine.Updater `json:"updater,omitempty"`
	// Update 主控要的那一次更新到哪一步了：另记在 updates 里，不在这一份里存
	Update machine.UpdateReport `json:"-"`
	// Rerun 要在那台机器上再跑一次命令，见 machine.Report
	Rerun bool `json:"rerun,omitempty"`
	// ScriptKeys 装着的程序认得哪几把钥匙签的安装脚本，见 Service.RerunCommand；核对不了的为空
	ScriptKeys []string `json:"scriptKeys,omitempty"`

	At     time.Time   `json:"at"`
	Timers ReadState   `json:"timers,omitempty"` // systemd 定时器；那时读指标的程序还没有答的为空
	Logs   ReadState   `json:"logs,omitempty"`   // 没有要收的为空
	Docker ReadState   `json:"docker,omitempty"` // 同上
	Files  []FileState `json:"files,omitempty"`
	// DockerLogs Docker 把容器的日志写成什么；不是 json-file 的读不了
	DockerLogs string `json:"dockerLogs,omitempty"`
	// Apps 收应用数据的口开了没有；没有选的为空。开在本机的哪两个端口，与容器里连得到的地址（Docker 的网桥，没有 Docker 为空）
	Apps       ReadState `json:"apps,omitempty"`
	AppsHTTP   int       `json:"appsHttp,omitempty"`
	AppsGRPC   int       `json:"appsGrpc,omitempty"`
	AppsDocker string    `json:"appsDocker,omitempty"`
}

// platform 装着的是给哪一种机器用的程序
func (in *Installed) platform() machine.Platform { return machine.PlatformOf(in.System, in.Arch) }

// maxModel 是哪一款最多写多长
const maxModel = 120

// maxScriptKeys 认得的钥匙那一行最多写多长：平时一两把
const maxScriptKeys = 256

var scriptKey = regexp.MustCompile(`^[0-9a-f]{16}$`)

// maxInstalledReport 安装脚本送回来的最多多大
const maxInstalledReport = 16 << 10

var errReport = errors.New("安装脚本送回来的读不懂")

// parseInstalled 读 machine.Report：一行一个「键=值」。那台机器上写的，可以是任何东西：只认知道的键与值，路径只认要它收的那几条
func parseInstalled(text string, wanted Collect, now time.Time) (Installed, error) {
	out := Installed{At: now.UTC().Truncate(time.Second)}
	if len(text) > maxInstalledReport {
		return out, errReport
	}
	lines := bufio.NewScanner(strings.NewReader(text))
	for lines.Scan() {
		key, value, _ := strings.Cut(lines.Text(), "=")
		state := ReadState(value)
		known := state == ReadOK || state == ReadMissing || state == ReadDenied || state == ReadUnsupported
		switch key {
		case "revision":
			if len(value) > 64 || strings.ContainsFunc(value, func(r rune) bool { return !strings.ContainsRune("0123456789abcdef", r) }) {
				return out, errReport
			}
			out.Revision = value
		case "program", "arch", "system":
			if len(value) > 64 || strings.ContainsFunc(value, func(r rune) bool {
				return !strings.ContainsRune("-._+", r) && (r > 'z' || !unicode.IsLetter(r) && !unicode.IsDigit(r))
			}) {
				return out, errReport
			}
			switch key {
			case "program":
				out.Program = value
			case "arch":
				out.Arch = value
			default:
				out.System = value
			}
		case "model":
			if utf8.ValidString(value) && len(value) <= maxModel && !strings.ContainsFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) {
				out.Model = value
			}
		case "built":
			if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 {
				out.Built = seconds
			}
		case "updater":
			if updater := machine.Updater(value); updater == machine.UpdaterReady || updater == machine.UpdaterOff {
				out.Updater = updater
			}
		case "update":
			out.Update, _ = machine.ParseUpdateReport(value)
		case "rerun":
			out.Rerun = value == "true"
		case "script_keys":
			if len(value) <= maxScriptKeys {
				out.ScriptKeys = slices.DeleteFunc(strings.Split(value, ","), func(id string) bool { return !scriptKey.MatchString(id) })
			}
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
			if (state == ReadOK || state == ReadMissing || state == ReadDenied || state == ReadNotAllowed) && slices.Contains(wanted.Files, file) && !slices.ContainsFunc(out.Files, func(f FileState) bool { return f.Path == file }) {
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

// Outdated 那台机器上要再跑一次命令。装着我们自己的 Agent 的，改了收什么它自己换上，只有要多给权限、收回权限时才要人去跑；
// 早先那种装法的，「收什么」改过了就要；最早那一版装的一直要
func (m Machine) Outdated() bool {
	switch in := m.Installed; {
	case in == nil:
		return m.InstalledByOlder()
	case in.Program != "":
		return in.Rerun && !m.Switching()
	default:
		return in.Revision != m.Collect.revision()
	}
}

// FollowsChanges 装着我们自己的 Agent：它隔一会儿来看一次收什么，变了自己换上
func (m Machine) FollowsChanges() bool { return m.Installed != nil && m.Installed.Program != "" }

// Switching 收什么改过了，那台机器上的 Agent 还没有说换上了：不用再跑命令
func (m Machine) Switching() bool {
	return m.FollowsChanges() && m.Installed.Revision != m.Collect.revision()
}

// OfficialPrograms 还是早先那种装法：几个官方程序、几个服务。照样能用，再跑一次命令就换成现在的一个
func (m Machine) OfficialPrograms() bool { return m.Installed != nil && m.Installed.Program == "" }

// DockerWritesFiles Docker 把容器的日志写成文件的那一种；别的读不了
const DockerWritesFiles = "json-file"

// Unreadable 选了要收的里面有读不了的：没有权限，或 Docker 不把日志写成文件。那时还没有的文件、没有装 Docker 的不算
func (m Machine) Unreadable() bool {
	in := m.Installed
	if in == nil || m.Outdated() || m.Switching() {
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
