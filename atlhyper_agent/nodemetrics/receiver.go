package nodemetrics

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/receiver"
	"go.opentelemetry.io/collector/scraper"
	"go.opentelemetry.io/collector/scraper/scrapererror"
	"go.opentelemetry.io/collector/scraper/scraperhelper"

	"AtlHyper/atlhyper_agent/nodemetrics/readset"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/metrics"
)

// receiverType 与 collectorconfig 生成的配置里写的一样
var receiverType = component.MustNewType("node_metrics")

// programsType 同一个接收器里读每个程序用量的那一半，出错时写在日志里的名字
var programsType = component.MustNewType("program_usage")

// disksType 送盘的健康的那一部分
var disksType = component.MustNewType("disk_health")

// Config 接收器的设置，由 atlhyper_station/collectorconfig 生成
type Config struct {
	scraperhelper.ControllerConfig `mapstructure:",squash"`

	Job      string `mapstructure:"job"`       // 写进 service.name
	NodeName string `mapstructure:"node_name"` // 查询按它认是哪台机器；外面的机器不写，是哪台由主控按令牌认
	Paths    Paths  `mapstructure:"paths"`

	Read readset.Set `mapstructure:"read"` // 读哪几样
	Runs string      `mapstructure:"runs"` // atlhyper-run 记下的在哪几个目录，可以带 *；外面的机器才有

	SkipPrograms bool   `mapstructure:"skip_programs"` // 不读每个程序用了多少
	Disks        string `mapstructure:"disks"`         // 盘的健康由另一个小程序写在哪个文件；空的不看
}

func (c *Config) Validate() error {
	var problems []error
	needed := map[string]string{"job": c.Job, "paths.proc": c.Paths.Proc, "paths.sys": c.Paths.Sys, "paths.root": c.Paths.Root}
	switch c.Read {
	case readset.Node:
		needed["node_name"] = c.NodeName
	case readset.Machine, readset.Scripts:
		needed["runs"] = c.Runs
	default:
		problems = append(problems, fmt.Errorf("不认得的读法 %q", c.Read))
	}
	for name, value := range needed {
		if value == "" {
			problems = append(problems, fmt.Errorf("没有写 %s", name))
		}
	}
	return errors.Join(problems...)
}

// NewFactory 接收器 node_metrics
func NewFactory() receiver.Factory {
	return receiver.NewFactory(receiverType, defaultConfig, receiver.WithMetrics(newReceiver, component.StabilityLevelStable))
}

func defaultConfig() component.Config {
	schedule := scraperhelper.NewDefaultControllerConfig()
	schedule.Timeout = 10 * time.Second // 同 Prometheus 抓取的默认
	return &Config{ControllerConfig: schedule}
}

func newReceiver(_ context.Context, set receiver.Settings, cfg component.Config, next consumer.Metrics) (receiver.Metrics, error) {
	c := cfg.(*Config)
	node := &node{config: c, writer: c.writer(set.BuildInfo.Version), log: logger.Module("NodeMetrics").Slog()}
	scrape, err := scraper.NewMetrics(node.scrape, scraper.WithStart(node.start))
	if err != nil {
		return nil, err
	}
	scrapers := []scraperhelper.ControllerOption{scraperhelper.AddMetricsScraper(receiverType, scrape)}
	if usage := newProgramUsage(c, node.writer, node.log); usage != nil {
		programs, err := scraper.NewMetrics(usage.scrape, scraper.WithStart(usage.start))
		if err != nil {
			return nil, err
		}
		scrapers = append(scrapers, scraperhelper.AddMetricsScraper(programsType, programs))
	}
	if disks := newDiskHealth(c, node.writer, node.log); disks != nil {
		health, err := scraper.NewMetrics(disks.scrape)
		if err != nil {
			return nil, err
		}
		scrapers = append(scrapers, scraperhelper.AddMetricsScraper(disksType, health))
	}
	return scraperhelper.NewMetricsController(&c.ControllerConfig, set, next, scrapers...)
}

func (c *Config) writer(version string) writer {
	w := writer{job: c.Job, nodeName: c.NodeName, version: version}
	switch c.Read {
	case readset.Machine:
		w.wanted = setOf(slices.Concat(metrics.MachineHardwareMetrics(), metrics.RedundancyMetrics()))
	case readset.Scripts:
		w.wanted = setOf(metrics.ScriptMetrics())
	default:
		w.wanted = setOf(slices.Concat(metrics.NodeExporterMetrics, metrics.RedundancyMetrics()))
	}
	return w
}

var machineRead atomic.Bool

// MachineRead 这个进程起来以后，读到过这台机器的指标没有
func MachineRead() bool { return machineRead.Load() }

type node struct {
	config *Config
	writer writer
	reader *reader
	log    *slog.Logger
}

func (n *node) start(context.Context, component.Host) error {
	source, err := openNode(n.config, n.log)
	if err != nil {
		return err
	}
	n.reader = newReader(source)
	return nil
}

// scrape 有几项没读成时，读成了的照样送
func (n *node) scrape(ctx context.Context) (pmetric.Metrics, error) {
	result, err := n.reader.read(ctx)
	if err != nil {
		return pmetric.NewMetrics(), err
	}
	if n.config.Read == readset.Machine {
		n.writer.rootDevice = rootDevice(n.config.Paths) // 每次现看：接着跑的时候也可能换
	}
	if n.config.Read == readset.Machine && runtime.GOOS == onMac {
		noteMacWhole(result.families)
	}
	if n.config.Read == readset.Scripts {
		noteTimers(result.families)
	}
	out := n.writer.write(result.families, originalChips(n.config.Paths.Sys), result.at)
	if n.config.Read == readset.Machine && out.DataPointCount() > 0 {
		machineRead.Store(true)
		addOwnMemory(out, stampOf(result.at)) // 算过有没有读到之后再加：它不是这台机器的读数
	}
	if result.err != nil {
		return out, scrapererror.NewPartialScrapeError(result.err, 1)
	}
	return out, nil
}
