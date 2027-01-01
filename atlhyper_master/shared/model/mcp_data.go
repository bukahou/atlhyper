package model

// MCPDataKind 外部程序经 MCP 看得到的一样东西（规格 MCPDataKind）：允许页按它写「它能看什么」
type MCPDataKind string

const (
	MCPSeesCluster        MCPDataKind = "cluster"        // 节点、工作负载、配置与它们现在的状态
	MCPSeesK8sEvents      MCPDataKind = "k8s_events"     // K8s 事件
	MCPSeesMetrics        MCPDataKind = "metrics"        // CPU、内存、磁盘、网络
	MCPSeesSLO            MCPDataKind = "slo"            // 入口的 SLO
	MCPSeesServices       MCPDataKind = "services"       // 服务的请求量、耗时、错误
	MCPSeesIncidents      MCPDataKind = "incidents"      // 事件与风险
	MCPSeesLogs           MCPDataKind = "logs"           // 应用日志的正文
	MCPSeesTraces         MCPDataKind = "traces"         // 链路的内容
	MCPSeesEnvValues      MCPDataKind = "env_values"     // 环境变量的值
	MCPSeesOperations     MCPDataKind = "operations"     // 做过的操作
	MCPSeesCommits        MCPDataKind = "commits"        // 发布带进来的提交
	MCPSeesContainerLogs  MCPDataKind = "container_logs" // 容器日志
	MCPSeesInvestigations MCPDataKind = "investigations" // AI 调查的结论
)
