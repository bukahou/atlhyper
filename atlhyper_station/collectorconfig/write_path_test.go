package collectorconfig

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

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
		if id == "logs/machines" { // 外面的机器的日志另写一张表
			want = exporterMachineLogs
		}
		if strings.HasSuffix(id, "/machine_apps") { // 外面的应用另排一队，见 machine_apps_test.go
			continue
		}
		if !slices.Equal(pl.Exporters, []string{want}) {
			t.Errorf("%s 走的是 %v，要 %s", id, pl.Exporters, want)
		}
	}
	if b := c.Exporters[exporterClickHouseMetrics].(clickhouseExporter).Queue.Batch; b != (writingBatch{FlushTimeout: "15s", MinSize: 8192}) {
		t.Errorf("指标攒批 %+v", b)
	}
}

// 链路与日志也一样：平时一批装不满，由时间决定多久写一次；排队的长度不跟着一批的大小变
func TestStation_EventsAreWrittenTogether(t *testing.T) {
	c := sampleParams().layout()
	for exporter, queued := range map[string]int{exporterClickHouse: 512000, exporterMachineLogs: 20480, exporterMachineApps: 20480} {
		q := c.Exporters[exporter].(clickhouseExporter).Queue
		if q.Batch != (writingBatch{FlushTimeout: "15s", MinSize: 2048}) {
			t.Errorf("%s 攒批 %+v", exporter, q.Batch)
		}
		if q.Size != queued {
			t.Errorf("%s 最多排 %d 条，要 %d", exporter, q.Size, queued)
		}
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

// 整批写不进去的先滤掉：没有类型的指标；早于保留期的（库收下也马上会删）—— 一次写入跨 100 天以上，ClickHouse 整批拒绝。
// 应用推来的三种信号都要经过；没写时刻的日志留着，库里用收到的时刻
func TestStation_DropsWhatCannotBeStored(t *testing.T) {
	p := sampleParams()
	p.ClickHouse.Retention = 48 * time.Hour
	c := p.layout()
	for _, id := range []string{"traces", "logs", "metrics", "metrics/ingress"} {
		if at := slices.Index(c.Service.Pipelines[id].Processors, processorUnwritable); at != 1 {
			t.Errorf("%s 要一进来就滤（内存上限之后）：%v", id, c.Service.Pipelines[id].Processors)
		}
	}
	const old = ` < Now() - Duration("48h")`
	got := c.Processors[processorUnwritable].(unwritableFilter)
	want := unwritableFilter{
		ErrorMode: ignoreErrors,
		Traces:    []string{`span.start_time` + old},
		Metrics:   []string{`metric.type == METRIC_DATA_TYPE_NONE`, `datapoint.flags == FLAG_NO_RECORDED_VALUE`, `datapoint.time` + old},
		Logs:      []string{`log.time_unix_nano != 0 and log.time` + old},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("得到 %+v\n要   %+v", got, want)
	}
	p.ClickHouse.Retention = 365 * 24 * time.Hour // 留得再久，一批里也不能有 100 天以上的
	if got := p.layout().Processors[processorUnwritable].(unwritableFilter).Traces[0]; !strings.Contains(got, `"2160h"`) {
		t.Errorf("最多 90 天：%s", got)
	}
}
