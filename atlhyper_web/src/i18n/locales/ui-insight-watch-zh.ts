// 总览「值得看一眼」每一行怎么了（代码见主控 phrases 的 codes_watch.go；发布之后变差的在 ui-release-after-zh.ts）
export const watchCodesZh = {
  "watch.anomaly": "{signal}，还没到报警的程度",
  "watch.goroutines": "协程（线程）{now} 个，平时 {usual} 个左右，还没到报警的程度",
  "watch.heap": "堆内存 {nowBytes}，平时 {usualBytes}左右，还没到报警的程度",
  "watch.pool": "{count} 个数据库连接池占满了，还没到报警的程度",
  "watch.node_usage": "{nodeMetric} {nowPct}%，平时 {usualPct}% 左右，还没到报警的程度",
  "watch.node_usage_high": "{nodeMetric} {nowPct}%，还没到报警的程度",
  "watch.node_condition": "节点自己报告 {condition}，还没到报警的程度",
  "watch.memory_near": "容器 {container} 的内存一直在上限的 {usedPct}% 左右，已经 {forSeconds}以上：上限 {limitBytes}，还差 {leftBytes}，没有再涨",
  "watch.memory_near_rising": "容器 {container} 的内存一直贴着上限，已经 {forSeconds}以上，还在涨：用到 {usedPct}%，上限 {limitBytes}，还差 {leftBytes}",
  "watch.memory_near_more": "贴着上限的容器一共 {count} 个，在容量页看全",
  "watch.slo_below": "可用 {availability}%，目标 {target}%（{span}）",
  "watch.slo_budget": "可用率刚好低于目标，允许出错的次数用完了（{span}）",
  "watch.slo_slow": "延迟没达标：P95 {p95Ms}，比目标 {targetMs} 慢 {overMs}（{span}）",
};

/** 节点的哪一项（主控 insight 的 {nodeMetric}） */
export const watchNodeMetricsZh: Record<string, string> = {
  cpu_usage: "CPU 用量", memory_usage: "内存用量", disk_usage: "磁盘用量",
  psi_cpu: "有任务在等 CPU 的时间占", psi_memory: "有任务在等内存的时间占", psi_io: "有任务在等磁盘的时间占",
};
