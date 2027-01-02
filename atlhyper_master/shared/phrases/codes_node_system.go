package phrases

// 节点页的结论里有不对才说的几样；都正常、没读到时一句都不出
const (
	CodeNodeConntrack     = "node.conntrack"      // {pct}：连接跟踪表快满了，满了之后新的连接建不起来
	CodeNodeClockUnsynced = "node.clock_unsynced" // {}：系统时钟没有在对时
	CodeNodeOOMKilled     = "node.oom_killed"     // {count}：开机以来因为内存不够被系统终止的进程（容器超过自己的上限也算）
)
