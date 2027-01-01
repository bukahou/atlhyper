package phrases

// 所看的时间段里才开始看这个集群：再往前没在看，不说成「没有」
const (
	CodeIncidentsQuietSince     = "incidents.quiet_since"     // {at}：从 at 才开始看，到现在没有事件（看了不满 7 天，不说「最近 7 天没有」）
	CodeBriefCalmLearning       = "brief.calm_learning"       // {at}：刚开始看，没发现问题，各项平时的水平还在学（不说「一切正常」「在平时的范围内」）
	CodeChangesRecordingStarted = "changes.recording_started" // {at}：从 at 才开始看这个集群，再往前有没有变更不知道
	CodeWatchAnomaly            = "watch.anomaly"             // {signal}：这一项和平时不太一样，还没到报警的程度
	CodeWatchGoroutines         = "watch.goroutines"          // {now, usual}：协程（线程）比平时多，还没到报警的程度
	CodeWatchHeap               = "watch.heap"                // {nowBytes, usualBytes}：堆内存比平时多，同上
	CodeWatchPool               = "watch.pool"                // {count}：几个数据库连接池占满了，同上
	CodeWatchNodeUsage          = "watch.node_usage"          // {nodeMetric, nowPct, usualPct}：节点的哪一项用量（或等它的时间）比平时多，同上
	CodeWatchNodeUsageHigh      = "watch.node_usage_high"     // {nodeMetric, nowPct}：同上，平时多少还没学出来
	CodeWatchNodeCondition      = "watch.node_condition"      // {condition}：节点自己报告的状态（MemoryPressure 等）
	CodeWatchMemoryNear         = "watch.memory_near"         // {container, usedPct, forSeconds, limitBytes, leftBytes}：容器的内存一直贴着上限，没有再涨
	CodeWatchMemoryRising       = "watch.memory_near_rising"  // 同上，还在涨
	CodeWatchMemoryMore         = "watch.memory_near_more"    // {count}：贴着上限的容器一共几个（只列最要紧的）
	CodeWatchSLOBelow           = "watch.slo_below"           // {availability, target, span}：目标窗口里的可用率低于目标
	CodeWatchSLOBudget          = "watch.slo_budget"          // {span}：失败的次数刚超过目标允许的，可用率四舍五入后和目标一样
	CodeWatchSLOSlow            = "watch.slo_slow"            // {p95Ms, targetMs, overMs, span}：目标窗口里的 P95 高过目标，差多少
)
