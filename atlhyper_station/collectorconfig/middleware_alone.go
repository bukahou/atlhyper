package collectorconfig

// MiddlewareParams 只管中间件的那一份：与 Station 的主要那一份在同一个进程里，各自起停。账号放好、改了、删了只重起它，应用的链路、日志、指标不断。
//
// 要的参数与主要那一份相同。两份合起来占的不超过只有一份的时候：
//   - 内存上限量的是整个进程，两份写同一个数，谁到了都拒收
//   - 队列与同时写的几路，它用 middlewareShare 这么多，从主要那一份写指标的里面扣掉
type MiddlewareParams struct{ StationParams }

const (
	exporterClickHouseMiddleware = "clickhouse/middleware" // ⛔ 不与主要那一份同名：它自己的指标靠导出的名字分是哪一份的
	middlewareSelfMetricsPort    = 8889
)

// middlewareShare 一分钟几百条，够装一批就行，一路写得完
var middlewareShare = QueueParams{Size: metricBatch / (eventBatch * metricPointsPerSpan), Consumers: 1}

// Validate 见 Params
func (p MiddlewareParams) Validate() error {
	var found problems
	found.check(p.StationParams.Validate())
	if !p.InMemory {
		found.add("配置写成文件时只有一份，中间件的就在里面")
	}
	return found.join()
}

func (p MiddlewareParams) layout() config {
	c := config{
		Receivers: components{},
		Processors: components{
			processorMemory:     limitMemory(p.Memory),
			processorResource:   stampResource(p.ClusterName),
			processorUnwritable: dropUnwritable(p.ClickHouse.Retention),
		},
		Exporters:  components{exporterClickHouseMiddleware: storeMetrics(p.StationParams, middlewareShare)},
		Extensions: components{},
		Service:    service{Pipelines: map[string]pipeline{}, Telemetry: exposeSelf("127.0.0.1", middlewareSelfMetricsPort)},
	}
	addMiddleware(&c, p.Accounts, exporterClickHouseMiddleware)
	return c
}

// shareWith 主要那一份写指标的让出 share 这么多，并替它抓它自己的指标
func (c *config) shareWith(share, queue QueueParams) {
	metrics := c.Exporters[exporterClickHouseMetrics].(clickhouseExporter)
	metrics.Queue.Size = max(metrics.Queue.Size-share.Size*eventBatch*metricPointsPerSpan, metricBatch)
	metrics.Queue.Consumers = max(queue.Consumers-share.Consumers, 1)
	c.Exporters[exporterClickHouseMetrics] = metrics
	addSelf(c, selfMetricsPort, middlewareSelfMetricsPort)
}
