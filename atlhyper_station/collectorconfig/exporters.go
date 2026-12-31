package collectorconfig

import (
	"net/url"
	"strings"
	"time"
)

type clickhouseExporter struct {
	Endpoint     string       `json:"endpoint"`
	Username     string       `json:"username,omitempty"`
	Password     string       `json:"password,omitempty"`
	Database     string       `json:"database"`
	TracesTable  string       `json:"traces_table_name"`
	MetricsTable string       `json:"metrics_table_name"`
	LogsTable    string       `json:"logs_table_name"`
	TTL          string       `json:"ttl"`
	Retry        retryPolicy  `json:"retry_on_failure"`
	Queue        writingQueue `json:"sending_queue"`
	Timeout      string       `json:"timeout"`
}

type retryPolicy struct {
	Enabled         bool   `json:"enabled"`
	InitialInterval string `json:"initial_interval"`
	MaxInterval     string `json:"max_interval"`
	MaxElapsedTime  string `json:"max_elapsed_time"`
}

// sendingQueue 排队的单位不写时是批：收到几批就占几格
type sendingQueue struct {
	Sizer     string `json:"sizer,omitempty"`
	Size      int    `json:"queue_size"`
	Consumers int    `json:"num_consumers"`
}

// writingQueue 等着写进库的：先排队，再从队里攒成批。排队按条数算，因为应用一次发来的有多有少
type writingQueue struct {
	Sizer           string       `json:"sizer"`
	Size            int          `json:"queue_size"`
	Consumers       int          `json:"num_consumers"`
	BlockOnOverflow bool         `json:"block_on_overflow"`
	Batch           writingBatch `json:"batch"`
}

// writingBatch 攒到 MinSize 条、或等了 FlushTimeout 就写一次
type writingBatch struct {
	FlushTimeout string `json:"flush_timeout"`
	MinSize      int    `json:"min_size"`
}

// passwordFromEnv 采集器启动时自己从环境变量读密码。⛔ 不经 literal：这里的 $ 就是要它展开的
const passwordFromEnv = "${env:CLICKHOUSE_PASSWORD}"

const (
	// eventBatch / eventFlush 链路与日志攒成多大一批、最多等多久
	eventBatch = 512
	eventFlush = 5 * time.Second

	// metricBatch / metricFlush 指标与抓取的间隔（15 秒）对齐：批的大小写到一个周期装不满，完全由时间决定，每 15 秒写一批。
	//
	// 和链路、日志一样攒（512 条、5 秒）时，一个周期的指标会被切成好几个很小的写入，ClickHouse 每次都要拿它与已有的
	// 大块重新合并：合并的选择对远小于 5 MiB 的块不设防，写进几百行就把几十万行重写一遍，CPU 长期被合并占着。
	// 代价是数据晚到最多约 30 秒；Agent 最短的查询窗口是 2 分钟，不受影响。
	metricBatch = 8192
	metricFlush = 15 * time.Second

	// metricPointsPerSpan 队列里指标的条数放宽到几倍：一个数据点比一条链路、一条日志小得多
	metricPointsPerSpan = 4

	// writeRetryLimit 一批写不进去时重试多久才放弃。
	//
	// 不写成 0（永远不放弃）：一批自己有问题、怎么都写不进去时，会一直占着同时在写的一路（知道的几种先滤掉了，见 dropUnwritable）。
	// 库一直写不进去的话，一天里每一路也只丢手上这一批
	writeRetryLimit = 24 * time.Hour
)

// storeEvents 链路与日志；storeMetrics 指标。分成两个导出：攒批的大小不一样，各排各的队
func storeEvents(p StationParams, q QueueParams) clickhouseExporter {
	return storeInClickHouse(p, q, q.Size*eventBatch, writingBatch{FlushTimeout: shortDuration(eventFlush), MinSize: eventBatch})
}

func storeMetrics(p StationParams, q QueueParams) clickhouseExporter {
	items := max(q.Size*eventBatch*metricPointsPerSpan, metricBatch) // 队列要装得下一批，否则采集器拒绝启动
	return storeInClickHouse(p, q, items, writingBatch{FlushTimeout: shortDuration(metricFlush), MinSize: metricBatch})
}

// storeInClickHouse 写进 ClickHouse。表由它自己建，表名是 Agent 的查询里写着的。
//
//   - 队列要长：写入一卡，进来的数据全堆在这里。每秒一万多条链路时，几十万条能缓半分钟左右。内存上限要跟着放大，见 MemoryParams。
//   - 队列满了就挡住：发送方等着，到了它自己的时限算这次没送成，由它重发。每台机器上的采集器据此把节点指标攒着、
//     把日志停在文件里；收下再丢的话它们以为送到了。应用那边等的是 SDK 的后台线程，不是应用的请求，见 README。
//   - 攒批也在这里做、不在前面单独一步：单独一步收下就算完，后面写没写进去不会告诉发送方。
func storeInClickHouse(params StationParams, q QueueParams, items int, batch writingBatch) clickhouseExporter {
	p := params.ClickHouse
	options := url.Values{"dial_timeout": {"10s"}, "compress": {"lz4"}}
	address := url.URL{Scheme: "tcp", Host: p.Address, RawQuery: options.Encode()}
	exporter := clickhouseExporter{
		Endpoint:     literal(address.String()),
		Database:     p.Database,
		TracesTable:  "otel_traces",
		MetricsTable: "otel_metrics",
		LogsTable:    "otel_logs",
		TTL:          shortDuration(p.Retention),
		Retry:        retryPolicy{Enabled: true, InitialInterval: "5s", MaxInterval: "30s", MaxElapsedTime: shortDuration(writeRetryLimit)},
		Queue:        writingQueue{Sizer: "items", Size: items, Consumers: q.Consumers, BlockOnOverflow: true, Batch: batch},
		Timeout:      "10s",
	}
	if p.Username != "" {
		exporter.Username, exporter.Password = literal(p.Username), passwordFromEnv
		if params.InMemory {
			exporter.Password = literal(p.Password)
		}
	}
	return exporter
}

// shortDuration 时长去掉结尾的零（168h0m0s 写成 168h）
func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
