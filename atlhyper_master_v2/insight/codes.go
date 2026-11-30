package insight

// scope
const (
	ScopeInfra = "infra"
)

// InsightCode 句子的代码（与规格里的 InsightCode 枚举一致，测试核对）
const (
	// 基础设施：粗体那句
	CodeInfraOffline     = "infra.offline"      // {offline, total}
	CodeInfraMemoryTight = "infra.memory_tight" // {total, node}
	CodeInfraDisk        = "infra.disk"         // {total, node}
	CodeInfraOK          = "infra.ok"           // {total}
	// 基础设施：补充句
	CodeInfraNodeMemory    = "infra.node_memory"      // {pct}：吃紧的那个节点内存用到多少
	CodeInfraNodeDisk      = "infra.node_disk"        // {pct}：吃紧的那个节点主磁盘用到多少
	CodeInfraPodRestarting = "infra.pod_restarting"   // {pod, restarts}：那个节点上重启最多的 Pod
	CodeInfraUsage         = "infra.usage"            // {cpuPct, memoryPct}：集群平均
	CodeInfraHardware      = "infra.hardware"         // {node, part}：硬件要注意的第一处
	CodeInfraHardwareMore  = "infra.hardware_more"    // {count}：另外还有几个节点硬件要注意
	CodeInfraNodesNoData   = "infra.nodes_no_reading" // {count}：几个节点没有读数
)

// 按钮
const (
	ActionViewNode     = "view_node"
	ActionViewCapacity = "view_capacity"
)

// 硬件部件（infra.hardware 的 part 参数）
const (
	PartDiskAwait = "disk_await"
	PartCPUTemp   = "cpu_temp"
	PartDiskTemp  = "disk_temp"
	PartOtherTemp = "other_temp"
	PartUndervolt = "undervolt"
	PartFan       = "fan"
	PartCPUFreq   = "cpu_freq"
)

// AllCodes 全部句子代码（核对规格用）
func AllCodes() []string {
	return []string{
		CodeInfraOffline, CodeInfraMemoryTight, CodeInfraDisk, CodeInfraOK,
		CodeInfraNodeMemory, CodeInfraNodeDisk, CodeInfraPodRestarting, CodeInfraUsage,
		CodeInfraHardware, CodeInfraHardwareMore, CodeInfraNodesNoData,
	}
}
