package collectorconfig

// config 采集器配置文件的骨架。各段的键是组件的编号（「类型」或「类型/名字」），值是那个组件的设置
type config struct {
	Receivers  components `json:"receivers"`
	Processors components `json:"processors"`
	Exporters  components `json:"exporters"`
	Extensions components `json:"extensions"`
	Service    service    `json:"service"`
}

type components map[string]any

type service struct {
	Extensions []string            `json:"extensions"`
	Pipelines  map[string]pipeline `json:"pipelines"`
	Telemetry  selfTelemetry       `json:"telemetry"`
}

// pipeline 一条管道：从哪收、依次经过哪些处理、往哪送
type pipeline struct {
	Receivers  []string `json:"receivers"`
	Processors []string `json:"processors"`
	Exporters  []string `json:"exporters"`
}
