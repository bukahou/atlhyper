package outside

import (
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/caarlos0/env/v11"

	"AtlHyper/atlhyper_agent/machineconfig"
	"AtlHyper/common/envkeys"
	"AtlHyper/model_v3/machine"
)

// Settings 安装脚本写好、由 systemd（Mac 上是 launchd）交过来的
type Settings struct {
	Master string `env:"ATLHYPER_TO,required,notEmpty"`    // 主控的地址
	Token  string `env:"ATLHYPER_TOKEN,required,notEmpty"` // 这台机器的令牌

	// 安装脚本照哪一份「收什么」给的权限（machine.Plan 的 Revision），给了哪几样：journal、docker
	GrantedFor string   `env:"ATLHYPER_GRANTED_FOR"`
	Granted    []string `env:"ATLHYPER_GRANTED"`

	// 早先那种装法用着的两个端口：应用已经在往那里送，换过来以后不变。没有的为 0
	AppsHTTP int `env:"APPS_HTTP_PORT"`
	AppsGRPC int `env:"APPS_GRPC_PORT"`
	// Updater 安装脚本装没装负责换程序的那个服务：ready，或安装时关掉了（off）；早先的脚本没有写，为空
	Updater machine.Updater `env:"ATLHYPER_UPDATES"`

	// Bridge 装的时候 Docker 说的网桥地址；网桥改过名字的机器自己认不出来
	Bridge string `env:"APPS_DOCKER"`

	// NamedFiles 准许读哪些日志文件的名单，安装脚本写的，只有 root 改得了；没有的一个文件都不读
	NamedFiles string `env:"ATLHYPER_NAMED_FILES" envDefault:"/etc/atlhyper-machine/files" macDefault:"/etc/atlhyper-machine/files"`

	StateRoot  string `env:"ATLHYPER_STATE_ROOT" envDefault:"/var/lib" macDefault:"/var/db"`                                           // 三个存东西的目录在哪下面
	Runs       string `env:"ATLHYPER_RUNS" envDefault:"/var/lib/atlhyper-machine-runs/*" macDefault:"/var/db/atlhyper-machine-runs/*"` // atlhyper-run 记下的
	RuntimeDir string `env:"ATLHYPER_RUNTIME_DIR" envDefault:"/run/atlhyper-machine" macDefault:"/var/db/atlhyper-machine-run"`        // 现在怎样写在这下面的 report 里，给安装脚本看
	Programs   string `env:"ATLHYPER_PROGRAMS" envDefault:"/opt/atlhyper-machine" macDefault:"/opt/atlhyper-machine"`                  // 程序在哪；换得怎样了也写在那里
	// MetricsEvery 多久读一次这台机器；不写照平时的（machineconfig）
	MetricsEvery time.Duration `env:"ATLHYPER_METRICS_EVERY"`
	Docker       string        `env:"ATLHYPER_DOCKER_SOCKET" envDefault:"/var/run/docker.sock"` // Mac 上不看 Docker
}

// 安装脚本给得了的两样权限
const (
	grantJournal = "journal"
	grantDocker  = "docker"
)

func (s Settings) has(grant string) bool { return slices.Contains(s.Granted, grant) }

// LoadSettings 从环境变量读；缺了、写错的一次说全
func LoadSettings() (Settings, error) { return loadSettings(runtime.GOOS) }

// loadSettings 没有写的那几样，Mac 与 Linux 平时放的地方不一样（macDefault、envDefault）
func loadSettings(system string) (Settings, error) {
	var options env.Options
	if system == machine.SystemMac {
		options.DefaultValueTagName = "macDefault"
	}
	s, err := env.ParseAsWithOptions[Settings](options)
	return s, envkeys.Named(err, Settings{})
}

// inState 一个存东西的目录（machineconfig.StateDir 这几个）实际在哪
func (s Settings) inState(dir string) string { return filepath.Join(s.StateRoot, filepath.Base(dir)) }

// namedDir 点名的文件打开之后放在哪，给接收器看
func (s Settings) namedDir() string { return filepath.Join(s.inState(machineconfig.StateDir), "named") }
