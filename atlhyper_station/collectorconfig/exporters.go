package collectorconfig

import (
	"net/url"
	"strings"
	"time"
)

type debugExporter struct {
	Verbosity string `json:"verbosity"`
}

type prometheusExporter struct {
	Endpoint  string `json:"endpoint"`
	Namespace string `json:"namespace"`
}

// exposeMetrics 把收到的指标再摆出来，给别的 Prometheus 抓
func exposeMetrics() prometheusExporter {
	return prometheusExporter{Endpoint: "0.0.0.0:8889", Namespace: "otel"}
}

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
	Queue        sendingQueue `json:"sending_queue"`
	Timeout      string       `json:"timeout"`
}

type retryPolicy struct {
	Enabled         bool   `json:"enabled"`
	InitialInterval string `json:"initial_interval"`
	MaxInterval     string `json:"max_interval"`
	MaxElapsedTime  string `json:"max_elapsed_time"`
}

type sendingQueue struct {
	Size      int `json:"queue_size"`
	Consumers int `json:"num_consumers"`
}

// passwordFromEnv 采集器启动时自己从环境变量读密码。⛔ 不经 literal：这里的 $ 就是要它展开的
const passwordFromEnv = "${env:CLICKHOUSE_PASSWORD}"

// storeInClickHouse 写进 ClickHouse。表由它自己建，表名是 Agent 的查询里写着的。
//
// 队列要长：写入一卡，进来的数据全堆在这里，排满了就丢。50 批在每秒一万多条链路时只够缓一两秒，下游稍微一停就丢数据；
// 1000 批（每批 512 条）能缓半分钟左右。内存上限要跟着放大，见 MemoryParams
func storeInClickHouse(p ClickHouseParams, q QueueParams) clickhouseExporter {
	options := url.Values{"dial_timeout": {"10s"}, "compress": {"lz4"}}
	address := url.URL{Scheme: "tcp", Host: p.Address, RawQuery: options.Encode()}
	exporter := clickhouseExporter{
		Endpoint:     literal(address.String()),
		Database:     p.Database,
		TracesTable:  "otel_traces",
		MetricsTable: "otel_metrics",
		LogsTable:    "otel_logs",
		TTL:          shortDuration(p.Retention),
		Retry:        retryPolicy{Enabled: true, InitialInterval: "5s", MaxInterval: "30s", MaxElapsedTime: "300s"},
		Queue:        sendingQueue{Size: q.Size, Consumers: q.Consumers},
		Timeout:      "10s",
	}
	if p.Username != "" {
		exporter.Username, exporter.Password = literal(p.Username), passwordFromEnv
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
