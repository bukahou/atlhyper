package nodemetrics

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/receiver"
	"go.opentelemetry.io/collector/scraper"
	"go.opentelemetry.io/collector/scraper/scrapererror"
	"go.opentelemetry.io/collector/scraper/scraperhelper"

	"AtlHyper/common/logger"
)

// receiverType 与 collectorconfig 生成的配置里写的一样
var receiverType = component.MustNewType("node_metrics")

// Config 接收器的设置，由 atlhyper_station/collectorconfig 生成
type Config struct {
	scraperhelper.ControllerConfig `mapstructure:",squash"`

	Job      string `mapstructure:"job"`       // 写进 service.name
	NodeName string `mapstructure:"node_name"` // 查询按它认是哪台机器
	Paths    Paths  `mapstructure:"paths"`
}

func (c *Config) Validate() error {
	var problems []error
	for name, value := range map[string]string{"job": c.Job, "node_name": c.NodeName, "paths.proc": c.Paths.Proc, "paths.sys": c.Paths.Sys, "paths.root": c.Paths.Root} {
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
	node := &node{config: c, writer: writer{job: c.Job, nodeName: c.NodeName, version: set.BuildInfo.Version}, log: logger.Module("NodeMetrics").Slog()}
	scrape, err := scraper.NewMetrics(node.scrape, scraper.WithStart(node.start))
	if err != nil {
		return nil, err
	}
	return scraperhelper.NewMetricsController(&c.ControllerConfig, set, next, scraperhelper.AddMetricsScraper(receiverType, scrape))
}

type node struct {
	config *Config
	writer writer
	reader *reader
	log    *slog.Logger
}

func (n *node) start(context.Context, component.Host) error {
	source, err := openNode(n.config.Paths, n.log)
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
	out := n.writer.write(result.families, originalChips(n.config.Paths.Sys), result.at)
	if result.err != nil {
		return out, scrapererror.NewPartialScrapeError(result.err, 1)
	}
	return out, nil
}
