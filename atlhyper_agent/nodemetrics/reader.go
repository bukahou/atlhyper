package nodemetrics

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent/nodemetrics/mac"
	"AtlHyper/atlhyper_agent/nodemetrics/readset"

	"github.com/alecthomas/kingpin/v2"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/node_exporter/collector"
)

// Paths 节点的 /proc、/sys 与根目录在哪。在容器里是挂进来的目录
type Paths struct {
	Proc string `mapstructure:"proc"`
	Sys  string `mapstructure:"sys"`
	Root string `mapstructure:"root"`
}

// collectorNames 集群里的节点打开 node_exporter 的哪几项：metrics.NodeExporterMetrics 里的每一个都由其中一项给，别的都不开
var collectorNames = []string{
	"arp", "conntrack", "cpu", "cpufreq", "diskstats", "entropy", "filefd", "filesystem", "hwmon", "loadavg", "meminfo",
	"netclass", "netdev", "netstat", "pressure", "sockstat", "softnet", "stat", "thermal_zone", "timex", "uname", "vmstat",
}

// 哪些文件系统不看。写明而不用库的默认：默认会跟着版本变
const (
	// hiddenMountPoints 系统自己的，与 kubelet、容器运行时给每个 Pod、每个容器挂的：它们跟着 Pod 涨，占的是下面真的盘的地方。
	// kubelet 与运行时放在哪里各家不同、也改得了，所以认它们自己起的、换了地方也不变的名字：
	//
	//	…/pods/<Pod 的 uid>/…             kubelet 给 Pod 挂的卷（uid 的写法；静态 Pod 的没有横线）
	//	…/plugins/kubernetes.io/…         kubelet 自己与 CSI 的全局挂载点
	//	…/kubelet/plugins/…               存储驱动自己的
	//	…/io.containerd.<插件>/…          containerd
	//	…/<64 位十六进制>/…               一个容器：Docker、CRI-O、containerd 都这样起名
	//	…/volumes/<名字>/_data            Docker、Podman 的卷
	hiddenMountPoints = `^/(dev|proc|sys|var/lib/docker/.+|var/lib/kubelet/.+|` +
		`(.+/)?(pods/[0-9a-f-]{32,36}/.+|plugins/kubernetes[.]io/.+|kubelet/plugins/.+|io[.]containerd[.][^/]+/.+|[0-9a-f]{64}|volumes/[^/]+/_data))($|/)`
	hiddenFSTypes = `^(autofs|binfmt_misc|bpf|cgroup2?|configfs|debugfs|devpts|devtmpfs|fusectl|hugetlbfs|iso9660|mqueue|nsfs|overlay|proc|procfs|pstore|rpc_pipefs|securityfs|selinuxfs|squashfs|sysfs|tracefs)$`
)

// presentOnly 软 RAID、ZFS、内存纠错：没有的机器上，库自己说没有，一行都不给
var presentOnly = []string{"mdadm", "zfs", "edac"}

// nodeNames 集群里的节点打开的全部
var nodeNames = slices.Concat(collectorNames, presentOnly)

// 外面的机器上另开的几项
var (
	machineNames = append([]string{"os"}, nodeNames...)
	scriptNames  = []string{"systemd", "textfile"}
)

// macNames Mac 上打开哪几项。读出来的在 mac 包里换成 Linux 的名字
var macNames = []string{"boottime", "cpu", "diskstats", "filesystem", "loadavg", "meminfo", "netdev", "os", "thermal", "uname"}

const onMac = "darwin"

// systemdUnits 只看服务与定时器
const systemdUnits = `.+[.](service|timer)`

// ownUnits 我们自己每小时读一次盘的那一对，不是这台机器上的脚本；它读没读成看它写下的文件
const ownUnits = `atlhyper-machine-disks[.](service|timer)`

// libraryFlags node_exporter 的库只认命令行参数，这里就是原来写在清单里的那几个
func (c *Config) libraryFlags(system string) []string {
	if system == onMac {
		flags := []string{"--collector.filesystem.mount-points-exclude=" + mac.HiddenMountPoints, "--collector.filesystem.fs-types-exclude=" + mac.HiddenFSTypes}
		for _, name := range macNames {
			flags = append(flags, "--collector."+name)
		}
		return flags
	}
	flags := []string{
		"--path.procfs=" + c.Paths.Proc,
		"--path.sysfs=" + c.Paths.Sys,
		"--path.rootfs=" + c.Paths.Root,
		// udev 的资料（磁盘的型号、序列号）用不到。目录不存在时库会记一条错误，给一个一定有的
		"--path.udev.data=/",
		"--collector.filesystem.mount-points-exclude=" + hiddenMountPoints,
		"--collector.filesystem.fs-types-exclude=" + hiddenFSTypes,
	}
	names := nodeNames
	if c.Read != readset.Node { // 两种读法在同一个进程里，参数要一样
		names = append(slices.Clone(machineNames), scriptNames...)
		flags = append(flags, "--collector.systemd.unit-include="+systemdUnits, "--collector.systemd.unit-exclude="+ownUnits, "--collector.textfile.directory="+c.Runs)
	}
	for _, name := range names {
		flags = append(flags, "--collector."+name)
	}
	return flags
}

// names 这一种读法读哪几项
func (c *Config) names(system string) []string {
	switch {
	case system == onMac:
		return macNames
	case c.Read == readset.Machine:
		return machineNames
	case c.Read == readset.Scripts:
		return scriptNames
	default:
		return nodeNames
	}
}

// library 库把参数与各项的状态放在全局变量里：一个进程只能读一台机器，参数只能给一次
var library struct {
	mu    sync.Mutex
	flags []string
}

var errOtherMachine = errors.New("这个进程已经在用另一组参数读机器了，一个进程只能读一台")

func setLibrary(flags []string) error {
	library.mu.Lock()
	defer library.mu.Unlock()
	if library.flags != nil {
		if !slices.Equal(library.flags, flags) {
			return errOtherMachine
		}
		return nil
	}
	if _, err := kingpin.CommandLine.Parse(flags); err != nil {
		return fmt.Errorf("设置 node_exporter 的库：%w", err)
	}
	collector.DisableDefaultCollectors() // 上面点了名的不受影响
	library.flags = flags
	return nil
}

// openNode 打开这台机器的读数
func openNode(c *Config, log *slog.Logger) (prometheus.Gatherer, error) {
	if err := setLibrary(c.libraryFlags(runtime.GOOS)); err != nil {
		return nil, err
	}
	node, err := collector.NewNodeCollector(log, c.names(runtime.GOOS)...)
	if err != nil {
		return nil, fmt.Errorf("打开节点的读数：%w", err)
	}
	registry := prometheus.NewRegistry()
	if err := registry.Register(node); err != nil {
		return nil, fmt.Errorf("登记节点的读数：%w", err)
	}
	if runtime.GOOS == onMac {
		return mac.AsLinux(registry), nil
	}
	return registry, nil
}

// maxStuckReads 最多留几次还没有回来的读。node_exporter 自己的上限是同时 40 个请求
const maxStuckReads = 40

var errTooManyStuck = fmt.Errorf("已经有 %d 次读节点没有回来，先不再读", maxStuckReads)

// reader 一次一次地读。一次读可能永远不回来（断了的网络盘，statfs 停在内核里），这时到时限就不等它，下一次照样读：
// 库会记住卡住的那个挂载点，之后跳过它
type reader struct {
	source prometheus.Gatherer
	stuck  chan struct{} // 每次读占一格，读完让出来
}

func newReader(source prometheus.Gatherer) *reader {
	return &reader{source: source, stuck: make(chan struct{}, maxStuckReads)}
}

type gathered struct {
	at       time.Time // 开始读的时刻
	families []*dto.MetricFamily
	err      error // 有几项没读成；families 里是读成了的
}

// read 读一次；ctx 到时限还没读完时回 ctx 的错
func (r *reader) read(ctx context.Context) (gathered, error) {
	select {
	case r.stuck <- struct{}{}:
	default:
		return gathered{}, errTooManyStuck
	}
	done := make(chan gathered, 1)
	go func() {
		defer func() { <-r.stuck }()
		at := time.Now()
		families, err := r.source.Gather()
		done <- gathered{at: at, families: families, err: err}
	}()
	select {
	case result := <-done:
		return result, nil
	case <-ctx.Done():
		return gathered{}, errors.Join(errors.New("读节点的指标没有在时限内读完"), ctx.Err())
	}
}
