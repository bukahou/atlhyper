package machines

// 收这台机器上的应用送来的那一个采集器。另起一个：应用送得再多，占的是它的内存、它的磁盘，机器自己的指标与日志不等它；
// 要听在 Docker 的网桥上，而那个地址开机时可能还没有，也不能连累机器自己的。

const (
	appsStateDir = "/var/lib/atlhyper-machine-apps"

	envAppsHTTP   = "APPS_HTTP_PORT" // 应用往哪两个端口送
	envAppsGRPC   = "APPS_GRPC_PORT"
	envAppsDocker = "APPS_DOCKER" // Docker 网桥的地址：容器里的应用连得到
)

// 主控收不了的时候最多在磁盘上存多少，满了之后新的丢掉
const (
	maxStoredTraces     = 100 << 20
	maxStoredAppLogs    = 30 << 20
	maxStoredAppMetrics = 20 << 20
	maxStoredApps       = maxStoredTraces + maxStoredAppLogs + maxStoredAppMetrics

	// maxAppRequest 应用一次最多送多大
	maxAppRequestMiB = 8
	// appsPerBatch 一批最多几个：压缩后要装得进主控收得下的（maxAppBatchBytes）
	appsPerBatch = 512
)

// shortenApps 应用写的东西没有上限（整段堆栈、整个请求体）：太长的截掉，一批太大会被整批丢掉。
// Substring 按字节切，会切在半个字上；truncate_all 不会，所以日志的正文借它一用
var shortenApps = map[string]any{
	"error_mode": "ignore",
	"trace_statements": []any{
		map[string]any{"context": "span", "statements": []string{`truncate_all(attributes, 16384)`}},
		map[string]any{"context": "spanevent", "statements": []string{`truncate_all(attributes, 16384)`}},
	},
	"log_statements": []any{map[string]any{"context": "log", "statements": []string{
		`truncate_all(attributes, 16384)`,
		`set(cache["body"], body) where IsString(body) and Len(body) > 16384`,
		`truncate_all(cache, 16384)`,
		`set(body, cache["body"]) where cache["body"] != nil`,
	}}},
}

func appsCollector(bridge bool) collectorConfig {
	c := baseCollector(appsStateDir)
	delete(c.Exporters, "otlp_http")
	listen := func(host string) map[string]any {
		return map[string]any{"protocols": map[string]any{
			"http": map[string]any{"endpoint": host + ":" + fromEnv(envAppsHTTP), "max_request_body_size": maxAppRequestMiB << 20},
			"grpc": map[string]any{"endpoint": host + ":" + fromEnv(envAppsGRPC), "max_recv_msg_size_mib": maxAppRequestMiB},
		}}
	}
	c.Receivers["otlp/machine"] = listen("127.0.0.1")
	receivers := []string{"otlp/machine"}
	if bridge {
		c.Receivers["otlp/containers"] = listen(fromEnv(envAppsDocker))
		receivers = append(receivers, "otlp/containers")
	}
	c.Processors["transform/apps"] = shortenApps
	pipelines := map[string]any{}
	for signal, stored := range map[string]int{"traces": maxStoredTraces, "metrics": maxStoredAppMetrics, "logs": maxStoredAppLogs} {
		exporter := sendToMaster(stored)
		exporter["endpoint"] = fromEnv(envAddress) + IngestAppsPrefix
		c.Exporters["otlp_http/"+signal] = exporter
		c.Processors["batch/"+signal] = map[string]any{"timeout": "5s", "send_batch_size": appsPerBatch, "send_batch_max_size": appsPerBatch}
		steps := []string{"memory_limiter", "transform/apps", "batch/" + signal}
		if signal == "metrics" {
			steps = []string{"memory_limiter", "batch/" + signal}
		}
		pipelines[signal] = pipelineOf(receivers, steps, []string{"otlp_http/" + signal})
	}
	c.Service["pipelines"] = pipelines
	return c
}
