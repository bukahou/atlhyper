package machine

// 站点把外面机器的数据交给同一个 Pod 里的采集器：交的一方是 atlhyper_agent_v2/service/machineintake，
// 收的一方是采集器的配置（common/collectorconfig 的 machines.go、machine_apps.go）。

// CollectorAddress 采集器收机器数据的口：只听本机，Pod 外面连不到
const CollectorAddress = "127.0.0.1:4319"

// 是哪台机器：采集器从这几个请求头里取
const (
	HeaderHost = "X-AtlHyper-Machine-Host" // 库里的主机标识（HostID）
	HeaderName = "X-AtlHyper-Machine-Name"
	HeaderID   = "X-AtlHyper-Machine-Id"
)

// CollectorAppsAddress 采集器收外面的机器上的应用数据的口，只听本机。与机器自己的分开：同一个口进来的指标，采集器分不出是谁的
const CollectorAppsAddress = "127.0.0.1:4320"
