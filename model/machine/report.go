package machine

import (
	"strconv"
	"strings"
	"time"
)

// ReadState 一样要收的，那台机器上读不读得了
type ReadState string

const (
	ReadOK      ReadState = "ok"
	ReadMissing ReadState = "missing" // 没有这个文件；没有 journalctl、Docker 没有在跑
	ReadDenied  ReadState = "denied"  // 有，但没有权限；收应用的口开不起来
	// ReadNotAllowed 没有去读：装的时候没有点名（或那时它指着别处）。要在那台机器上再跑一次命令
	ReadNotAllowed ReadState = "not_allowed"
	// ReadUnsupported 这种系统上收不了，与权限无关，再跑一次命令也没有用
	ReadUnsupported ReadState = "unsupported"
)

// SystemMac 报告里写着的系统（Report.System）
const SystemMac = "darwin"

// FileState 一条日志文件的路径
type FileState struct {
	Path  string    `json:"path"`
	State ReadState `json:"state"`
}

// Report 机器上现在怎样：Agent 起来、换了收什么、读得了的变了时送给主控。早先由安装脚本装完之后送一次（没有 Program）。
//
// 写成几行「键=值」：安装脚本也要读。以后只加键，不认得的键主控跳过
type Report struct {
	Revision string // 照哪一份「收什么」（Plan.Revision）
	Program  string // 装着的 Agent 是哪一版
	Arch     string // amd64、arm64
	System   string // SystemMac；Linux 的不写，早先的程序也没有写过
	Model    string // 是哪一款，给人看的；只有 Mac 有
	// Built 装着的那一版的时刻；说不出的为零值（本地编的）
	Built time.Time
	// Updater 能不能从网页更新；Update 主控要的那一次到哪一步了，从来没有要过的为空
	Updater Updater
	Update  UpdateReport
	// Rerun 要在那台机器上再跑一次安装的命令：现在收的要多给权限，或给过的权限用不着了
	Rerun bool
	// ScriptKeys 装着的程序认得哪几把钥匙签的安装脚本（agentrelease.Keys.IDs）：主控给的是其中一把签的，再跑一次时就用 RerunCommand。
	// 没有这个本事的程序、本地编的为空
	ScriptKeys []string

	Timers     ReadState // systemd 定时器；还没有问到的为空
	Logs       ReadState // 系统日志；没有要收的为空
	Docker     ReadState // 同上
	DockerLogs string    // Docker 把容器的日志写成什么
	Files      []FileState
	Apps       ReadState // 收应用的口；没有选的为空
	AppsHTTP   int
	AppsGRPC   int
	AppsDocker string // 容器里连得到的地址；没有 Docker 为空
}

// Encode 写成几行
func (r Report) Encode() string {
	lines := []string{"revision=" + r.Revision, "program=" + r.Program, "arch=" + r.Arch, "rerun=" + strconv.FormatBool(r.Rerun),
		"timers=" + string(r.Timers), "logs=" + string(r.Logs), "docker=" + string(r.Docker), "docker_logs=" + r.DockerLogs, "apps=" + string(r.Apps)}
	if r.System != "" {
		lines = append(lines, "system="+r.System)
	}
	if r.Model != "" {
		lines = append(lines, "model="+strings.Join(strings.Fields(r.Model), " "))
	}
	if !r.Built.IsZero() {
		lines = append(lines, "built="+strconv.FormatInt(r.Built.Unix(), 10))
	}
	if r.Updater != "" {
		lines = append(lines, "updater="+string(r.Updater))
	}
	if len(r.ScriptKeys) > 0 {
		lines = append(lines, "script_keys="+strings.Join(r.ScriptKeys, ","))
	}
	if r.Update.ID != "" {
		lines = append(lines, "update="+r.Update.Encode())
	}
	if r.Apps == ReadOK {
		lines = append(lines, "apps_http="+strconv.Itoa(r.AppsHTTP), "apps_grpc="+strconv.Itoa(r.AppsGRPC), "apps_docker="+r.AppsDocker)
	}
	for _, f := range r.Files {
		lines = append(lines, "file="+string(f.State)+" "+f.Path)
	}
	return strings.Join(lines, "\n") + "\n"
}
