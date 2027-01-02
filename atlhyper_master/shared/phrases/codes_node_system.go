package phrases

// 节点页的结论里有不对才说的几样；都正常、没读到时一句都不出
const (
	CodeNodeConntrack     = "node.conntrack"       // {pct}：连接跟踪表快满了，满了之后新的连接建不起来
	CodeNodeClockUnsynced = "node.clock_unsynced"  // {}：系统时钟没有在对时
	CodeNodeOOMKilled     = "node.oom_killed"      // {count, hours}：最近几小时里新增的因为内存不够被系统终止的进程（容器超过自己的上限也算）
	CodeInfraConntrack    = "infra.conntrack"      // {count, node, pct}：几个节点的连接跟踪表快满了，最满的是哪个
	CodeInfraClock        = "infra.clock_unsynced" // {count, node}：几个节点没有在对时，其中第一个
	CodeInfraCPUProbe     = "infra.cpu_probe"      // {celsius}：偏高的不是 CPU 自带的探头时，CPU 自带的那个同一段时间的平均
)
