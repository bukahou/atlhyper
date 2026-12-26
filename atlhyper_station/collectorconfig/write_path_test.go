package collectorconfig

import (
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
)

// 库写不进去时，发送方要知道：每台机器上的采集器据此攒着节点指标、把日志停在文件里。
// 所以从收下到写库中间 ⛔ 不能有一步「收下就算完」（batch 处理器就是），队列满了要挡住，不按时间很快放弃
func TestStation_FullQueuePushesBack(t *testing.T) {
	c := sampleParams().layout()
	for id := range c.Processors {
		if id == "batch" || strings.HasPrefix(id, "batch/") {
			t.Errorf("%s 收下就算完，后面写没写进去发送方不知道", id)
		}
	}
	for id, pl := range c.Service.Pipelines {
		for _, name := range pl.Exporters {
			exporter := c.Exporters[name].(clickhouseExporter)
			if q := exporter.Queue; !q.BlockOnOverflow || q.Sizer != "items" || q.Size < q.Batch.MinSize {
				t.Errorf("%s 写库的队列 %+v", id, q)
			}
			if exporter.Retry.MaxElapsedTime != "24h" {
				t.Errorf("%s 重试 %s 就放弃", id, exporter.Retry.MaxElapsedTime)
			}
		}
	}
}

// 写入不能变碎：指标全部走同一个导出，每 15 秒一批；和链路、日志分开攒
func TestStation_MetricsAreWrittenTogether(t *testing.T) {
	c := sampleParams().layout()
	for id, pl := range c.Service.Pipelines {
		want := exporterClickHouse
		if strings.HasPrefix(id, "metrics") {
			want = exporterClickHouseMetrics
		}
		if !slices.Equal(pl.Exporters, []string{want}) {
			t.Errorf("%s 走的是 %v，要 %s", id, pl.Exporters, want)
		}
	}
	if b := c.Exporters[exporterClickHouseMetrics].(clickhouseExporter).Queue.Batch; b != (writingBatch{FlushTimeout: "15s", MinSize: 8192}) {
		t.Errorf("指标攒批 %+v", b)
	}
}

// 队列给得再短也要装得下一批，否则采集器拒绝启动
func TestStation_QueueHoldsOneBatch(t *testing.T) {
	p := sampleParams()
	p.Queue.Size = 1
	c := p.layout()
	for id, e := range c.Exporters {
		if q := e.(clickhouseExporter).Queue; q.Size < q.Batch.MinSize {
			t.Errorf("%s：队列 %d 条，一批 %d 条", id, q.Size, q.Batch.MinSize)
		}
	}
}

// 抓的是采集器自己真的听着的端口；它不能被当成一个应用
func TestStation_ScrapesItself(t *testing.T) {
	c := sampleParams().layout()
	job := c.Receivers[receiverSelf].(prometheusReceiver).Config.ScrapeConfigs[0]
	self := c.Service.Telemetry.Metrics.Readers[0].Pull.Exporter.Prometheus
	if self.Port != selfMetricsPort || !slices.Equal(job.Static[0].Targets, []string{"127.0.0.1:8888"}) {
		t.Errorf("抓 %v，听的是 %s:%d", job.Static[0].Targets, self.Host, self.Port)
	}
	if !self.WithoutTypeSuffix || !self.WithoutUnits || !self.WithoutScopeInfo {
		t.Error("名字后面不能加后缀：查询按采集器自己的名字找")
	}
	resource := scrapedResource(job.JobName, "127.0.0.1:8888")
	points := []flowPoint{{name: "up", resource: resource}}
	for _, name := range query.CollectorIntakeMetrics() {
		if !kept(job.MetricRelabel, map[string]string{labelMetricName: name}) {
			t.Errorf("没有留下 %s", name)
		}
		points = append(points, flowPoint{name: name, resource: resource, attrs: map[string]string{"exporter": "clickhouse"}})
	}
	stored := runPipeline(t, c, "metrics/self", points)
	if len(stored) != len(points)-1 {
		t.Errorf("入库 %d 条，要 %d 条", len(stored), len(points)-1)
	}
	for _, p := range stored {
		if p.resource["service.name"] != "" || p.resource["cluster.name"] == "" || p.attrs["exporter"] != "clickhouse" {
			t.Errorf("%s：资源属性 %v，数据点属性 %v", p.name, p.resource, p.attrs)
		}
	}
}
