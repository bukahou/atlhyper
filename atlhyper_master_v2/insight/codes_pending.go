package insight

// 节点的 CPU 用量不知道时的说法：⛔ 不写 0%
const (
	CodeInfraCPUPending     = "infra.cpu_pending"      // {}：CPU 用了多少还没有数（刚开始采，要两次采样）
	CodeNodeUsageCPUPending = "node.usage_cpu_pending" // {memoryPct}：同上，内存有数
	CodeNodeMemoryUsage     = "node.memory_usage"      // {memoryPct}：CPU 没采到，只说内存
)
