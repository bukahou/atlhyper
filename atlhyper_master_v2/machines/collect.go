package machines

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"AtlHyper/model_v3/machine"
)

// LogLevel 系统日志收到哪一级
type LogLevel string

const (
	LogsWarning LogLevel = machine.LogsWarning // 警告以上
	LogsAll     LogLevel = machine.LogsAll
	LogsOff     LogLevel = machine.LogsOff
)

// 另外的日志文件：最多几条、每条最多多长。一条可以是一批文件（带 *）
const (
	maxFiles    = 20
	maxFilePath = 256
)

// Collect 一台机器上收什么；指标与脚本一直收，不在里面
type Collect struct {
	Logs   LogLevel `json:"logs"`
	Docker bool     `json:"docker"` // 机器上有 Docker 时，容器与它们的日志
	Files  []string `json:"files"`  // 另外的日志文件：绝对路径，可以带 *
	// Apps 在本机开一个口，收这台机器上的应用用 OpenTelemetry 送来的
	Apps bool `json:"apps,omitempty"`
	// NoPrograms 不读每个程序用了多少。反着记：早先登记的机器没有这一项，是读的
	NoPrograms bool `json:"noPrograms,omitempty"`
}

// NothingMore 只收指标（连同每个程序用了多少）与脚本；加这一项之前登记的机器就是这样
func NothingMore() Collect { return Collect{Logs: LogsOff, Files: []string{}} }

// 收什么写得不对的几种
var (
	ErrLogLevel      = errors.New("系统日志收到哪一级只有 warning、all、off")
	ErrTooManyFiles  = errors.New("另外的日志文件最多 20 条")
	ErrFilePath      = errors.New("日志文件要写绝对路径，不能有 .. ，最长 256 个字符；* 只能写在目录下面，不能连着写两个")
	ErrFileNotForLog = errors.New("这个目录下面的不是日志文件")
)

// CollectError 收什么写得不对：Path 是哪一条路径，说的不是路径时为空
type CollectError struct {
	Path string
	Err  error
}

func (e *CollectError) Error() string { return e.Err.Error() }
func (e *CollectError) Unwrap() error { return e.Err }

// notForLogs 下面都不是普通文件：读一个设备、一个内核接口可以永远读不完
var notForLogs = []string{"/proc", "/sys", "/dev"}

// normalize 去掉多余的空白、空行与重复的，核对写得对不对；不对时另给出是哪一条路径
func (c Collect) normalize() (Collect, string, error) {
	switch c.Logs {
	case LogsWarning, LogsAll, LogsOff:
	default:
		return c, "", ErrLogLevel
	}
	files := []string{}
	for _, f := range c.Files {
		f = strings.TrimSpace(f)
		if f == "" || slices.Contains(files, f) {
			continue
		}
		if err := checkFile(f); err != nil {
			return c, f, err
		}
		files = append(files, f)
	}
	if len(files) > maxFiles {
		return c, "", ErrTooManyFiles
	}
	c.Files = files
	return c, "", nil
}

func checkFile(f string) error {
	first, _, nested := strings.Cut(strings.TrimPrefix(f, "/"), "/")
	switch {
	case !path.IsAbs(f), path.Clean(f) != f, f == "/", len(f) > maxFilePath, !utf8.ValidString(f), strings.ContainsFunc(f, unicode.IsControl):
		return ErrFilePath
	case strings.Contains(f, "**"), strings.Contains(first, "*") || !nested: // ** 是整个目录树；放在最上面一层等于全盘找
		return ErrFilePath
	}
	for _, dir := range notForLogs {
		if strings.HasPrefix(f, dir+"/") {
			return ErrFileNotForLog
		}
	}
	return nil
}

// revision 这一份的指纹：机器装好之后带回来，对得上就是照现在的装的
func (c Collect) revision() string {
	h := sha256.New()
	docker := "docker=false"
	if c.Docker {
		docker = "docker=true"
	}
	parts := append([]string{string(c.Logs), docker}, c.Files...)
	if c.Apps { // 没有选的，与加这一项之前是同一个指纹：装着的机器不用再跑一次
		parts = append(parts, "apps=true")
	}
	if c.NoPrograms { // 同上：没有关的指纹不变
		parts = append(parts, "programs=off")
	}
	for _, part := range parts {
		_, _ = h.Write([]byte(part + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// plan 给安装脚本与机器上的 Agent 看的
func (c Collect) plan() machine.Plan {
	return machine.Plan{Revision: c.revision(), Logs: string(c.Logs), Docker: c.Docker, Apps: c.Apps, NoPrograms: c.NoPrograms, Files: c.Files}
}
