package collectorconfig

import (
	"slices"
	"strings"
	"testing"
)

// 编在程序里的两份：中间件只在后一份里，两份占的队列与路数合起来不超过只有一份的时候，自己的指标分得开
func TestMiddlewareParams_ApartFromTheMainOne(t *testing.T) {
	p := sampleParams()
	p.Scrape.Middleware = true
	asFile := p.layout()
	p.InMemory = true
	main, alone := p.layout(), MiddlewareParams{p}.layout()

	for name := range main.Service.Pipelines {
		if strings.Contains(name, "middleware") {
			t.Errorf("主要那一份里还有 %s", name)
		}
	}
	if len(alone.Service.Pipelines) != 1 || !slices.Equal(alone.Service.Pipelines["metrics/middleware"].Processors, asFile.Service.Pipelines["metrics/middleware"].Processors) {
		t.Errorf("只管中间件的那一份：%+v", alone.Service.Pipelines)
	}
	whole := asFile.Exporters[exporterClickHouseMetrics].(clickhouseExporter).Queue
	left, own := main.Exporters[exporterClickHouseMetrics].(clickhouseExporter).Queue, alone.Exporters[exporterClickHouseMiddleware].(clickhouseExporter).Queue
	if left.Size+own.Size != whole.Size || left.Consumers+own.Consumers != whole.Consumers || own.Size < own.Batch.MinSize {
		t.Errorf("原来排 %d 条、%d 路，现在是 %d + %d 条、%d + %d 路", whole.Size, whole.Consumers, left.Size, own.Size, left.Consumers, own.Consumers)
	}
	for name := range alone.Exporters { // 它们自己的指标落库时只靠名字分是哪一份的
		if main.Exporters[name] != nil {
			t.Errorf("两份都有 %s", name)
		}
	}
	targets := func(c config) []string {
		return c.Receivers[receiverSelf].(prometheusReceiver).Config.ScrapeConfigs[0].Static[0].Targets
	}
	if got := targets(main); !slices.Equal(got, []string{"127.0.0.1:8888", "127.0.0.1:8889"}) {
		t.Errorf("抓自己的指标：%q", got)
	}
	if port := alone.Service.Telemetry.Metrics.Readers[0].Pull.Exporter.Prometheus.Port; port != middlewareSelfMetricsPort {
		t.Errorf("它自己的指标摆在 %d", port)
	}
	p.Scrape.Middleware = false
	if got := targets(p.layout()); len(got) != 1 {
		t.Errorf("没有开着时没有第二份，不去抓：%q", got)
	}
	p.InMemory = false
	if err := (MiddlewareParams{p}).Validate(); err == nil {
		t.Error("写成文件的没有这一份")
	}
}
