package cluster

// Telemetry 的取值
const (
	// TelemetryClickHouse Agent 接了遥测的存储（现在连不连得上另说）
	TelemetryClickHouse = "clickhouse"
	// TelemetryNone 没有装遥测：链路、日志、指标、SLO 本来就没有，不是没取到
	TelemetryNone = "none"
)

// TelemetryNotInstalled 这个集群明确没有装遥测；旧版 Agent 没说的不算
func (s *ClusterSnapshot) TelemetryNotInstalled() bool {
	return s != nil && s.Telemetry == TelemetryNone
}
