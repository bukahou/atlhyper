package machine

import (
	"slices"
	"strings"
)

// 从网页更新一台机器上的 Agent：主控在 Plan 里说要换（只有一个编号，换成什么由发布说明与签名定，见 common/agentrelease），
// 机器在 Report 里说到哪一步了。

// Platform 程序给哪一种机器用：系统与架构，写法与 runtime.GOOS、GOARCH 一样
type Platform struct{ OS, Arch string }

// PlatformOf 报告里写着的系统与架构（Report.System、Arch）；没有写系统的是 Linux
func PlatformOf(system, arch string) Platform {
	if system == "" {
		system = "linux"
	}
	return Platform{OS: system, Arch: arch}
}

func (p Platform) String() string { return p.OS + "-" + p.Arch }

// ReleaseFile 这一种机器用的程序的发布说明叫什么；与程序（ProgramFile）放在一起，下载的地址都是 ProgramsPath 加上它
func (p Platform) ReleaseFile() string { return "atlhyper-agent-" + p.String() + ".release" }

// ProgramFile 这一种机器用的程序，gzip 压缩着
func (p Platform) ProgramFile() string { return "atlhyper-agent-" + p.String() + ".gz" }

// ProgramsPath 从主控下载程序与安装脚本的地方；不用令牌
const ProgramsPath = "/machines/"

// InstallScriptFile 安装脚本；InstallScriptRelease 它的说明（agentrelease.Script），主控带着的脚本签过名才有
const (
	InstallScriptFile    = "install.sh"
	InstallScriptRelease = InstallScriptFile + ".release"
)

// RerunCommand 装过的机器上再跑一次安装脚本：装着的程序从主控拿来，核对过签名再跑（atlhyper_agent/reinstall）
const RerunCommand = "sudo /opt/atlhyper-machine/bin/atlhyper-agent update"

// Updater 那台机器上能不能从网页更新
type Updater string

const (
	UpdaterReady Updater = "ready"
	UpdaterOff   Updater = "off" // 安装时关掉了
	// UpdaterMissing 装的时候还没有这一样：再跑一次命令就有了。报告里没有写的也是它
	UpdaterMissing Updater = "missing"
)

// UpdatePhase 一次更新到哪一步了
type UpdatePhase string

const (
	UpdateDownloading UpdatePhase = "downloading"
	UpdateReplacing   UpdatePhase = "replacing" // 换上了、重启了，正在看新的成不成；不成就换回来
	UpdateDone        UpdatePhase = "done"
	UpdateFailed      UpdatePhase = "failed" // 装着的还是原来那一版
)

// UpdateReason 为什么没有换成
type UpdateReason string

const (
	ReasonDownload  UpdateReason = "download"  // 下载不下来
	ReasonNoSpace   UpdateReason = "no_space"  // 磁盘不够
	ReasonUnsigned  UpdateReason = "unsigned"  // 没有签名
	ReasonSignature UpdateReason = "signature" // 签名对不上
	ReasonOlder     UpdateReason = "older"     // 不比装着的新
	ReasonPlatform  UpdateReason = "platform"  // 不是给这种机器的
	ReasonDamaged   UpdateReason = "damaged"   // 与说明里的校验和对不上
	ReasonUnproven  UpdateReason = "unproven"  // 装着的这一版说不出自己是什么时候的，比不了新旧

	ReasonUpdaterSilent UpdateReason = "updater_silent" // 负责换的那个服务没有动
	ReasonReplace       UpdateReason = "replace"        // 换上去的那一下没有做成
	ReasonExited        UpdateReason = "exited"         // 新的起来就退出了，换回来了
	ReasonNotReaching   UpdateReason = "not_reaching"   // 新的在时限内没有把指标送到，换回来了
	ReasonInterrupted   UpdateReason = "interrupted"    // 换到一半机器停了，起来以后换回来了

	ReasonNoAnswer UpdateReason = "no_answer" // 等不到那台机器说怎样了。只由主控写
)

// UpdateReasons 全部的原因
func UpdateReasons() []UpdateReason { return append(slices.Clone(reportedReasons), ReasonNoAnswer) }

var reportedReasons = []UpdateReason{ReasonDownload, ReasonNoSpace, ReasonUnsigned, ReasonSignature, ReasonOlder, ReasonPlatform, ReasonDamaged, ReasonUnproven,
	ReasonUpdaterSilent, ReasonReplace, ReasonExited, ReasonNotReaching, ReasonInterrupted}

// UpdateReport 机器说的：主控要的那一次更新到哪一步了
type UpdateReport struct {
	ID     string // Plan.Update
	Phase  UpdatePhase
	Reason UpdateReason // 没有换成时
}

// Encode 写成一行里的一个值
func (u UpdateReport) Encode() string {
	return strings.TrimSpace(u.ID + " " + string(u.Phase) + " " + string(u.Reason))
}

// ParseUpdateReport 读回来；认不得的 ok 为假
func ParseUpdateReport(text string) (u UpdateReport, ok bool) {
	fields := strings.Split(text, " ")
	if len(fields) != 2 && len(fields) != 3 || !IsUpdateID(fields[0]) {
		return UpdateReport{}, false
	}
	u = UpdateReport{ID: fields[0], Phase: UpdatePhase(fields[1])}
	if len(fields) == 3 {
		u.Reason = UpdateReason(fields[2])
	}
	switch u.Phase {
	case UpdateDownloading, UpdateReplacing, UpdateDone:
		return u, u.Reason == ""
	case UpdateFailed:
		return u, slices.Contains(reportedReasons, u.Reason)
	}
	return UpdateReport{}, false
}

// IsUpdateID 像不像一次更新的编号：十六进制
func IsUpdateID(id string) bool {
	return id != "" && len(id) <= 32 && strings.Trim(id, "0123456789abcdef") == ""
}
