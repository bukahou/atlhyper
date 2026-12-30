package machineconfig

import (
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// DockerSocket Docker 听在哪
const DockerSocket = "/var/run/docker.sock"

// dockerPart 在跑的容器与它们的日志
func dockerPart(p place) collectorConfig {
	c := p.base()
	c.Exporters["otlp_http"] = p.send(machine.IngestPath, maxStoredBytes)
	unused, kept := map[string]any{"enabled": false}, map[string]any{"enabled": true}
	c.Receivers["docker_stats"] = map[string]any{
		"endpoint": "unix://" + p.dockerSocket, "collection_interval": "60s", "timeout": "20s",
		"api_version": "", // 与那台机器上的 Docker 商量用哪一版；写死的话太旧、太新的都连不上
		// 是不是 compose 起的、是不是一次性的：判「停了」用
		"container_labels_to_metric_labels": map[string]string{"com.docker.compose.project": metrics.LabelComposeProject, "com.docker.compose.oneoff": metrics.LabelComposeOneOff},
		"metrics": map[string]any{
			metrics.MetricContainerCPU: kept, metrics.MetricContainerMemory: kept, metrics.MetricContainerRestarts: kept, metrics.MetricContainerUptime: kept,
			"container.blockio.io_service_bytes_recursive": unused, "container.cpu.usage.kernelmode": unused, "container.cpu.usage.total": unused, "container.cpu.usage.usermode": unused,
			"container.memory.file": unused, "container.memory.percent": unused, "container.memory.total_cache": unused, "container.memory.usage.limit": unused,
			"container.network.io.usage.rx_bytes": unused, "container.network.io.usage.rx_dropped": unused, "container.network.io.usage.tx_bytes": unused, "container.network.io.usage.tx_dropped": unused,
		},
	}
	// 停着的 docker_stats 不给：看目录还在不在，认得出是停了还是删掉了
	c.Receivers["file_stats"] = map[string]any{
		"include": p.dockerRoot + "/containers/*", "collection_interval": "60s",
		"metrics": map[string]any{metrics.MetricFileCount: kept, metrics.MetricFileChanged: kept, "file.size": unused},
	}
	c.Receivers["file_log/docker"] = map[string]any{
		"include": []string{p.dockerRoot + "/containers/*/*-json.log"}, "start_at": "end", "storage": "file_storage", "poll_interval": "1s",
		"max_log_size": 64 << 10, "max_concurrent_files": 64, "include_file_path": true, "include_file_name": false, "on_truncate": "read_whole_file",
		"operators": []any{map[string]any{"type": "container", "format": "docker", "add_metadata_from_filepath": false, "on_error": "drop_quiet"}},
	}
	pipelines := map[string]any{"metrics": pipelineOf([]string{"docker_stats", "file_stats"}, []string{"memory_limiter"}, []string{"otlp_http"})}
	c.addLogs(p, pipelines, "file_log/docker")
	c.Service["pipelines"] = pipelines
	return c
}
