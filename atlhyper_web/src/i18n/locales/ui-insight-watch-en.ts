// Overview, "worth a look": what is off in each row (codes in the Master’s phrases/codes_watch.go)
export const watchCodesEn = {
  "watch.anomaly": "{signal}, not enough to alert",
  "watch.goroutines": "{now} goroutines (threads), usually about {usual}, not enough to alert",
  "watch.heap": "Heap at {nowBytes}, usually about {usualBytes}, not enough to alert",
  "watch.pool": "{count} {count|database connection pool is|database connection pools are} full, not enough to alert",
  "watch.node_usage": "{nodeMetric} at {nowPct}%, usually about {usualPct}%, not enough to alert",
  "watch.node_usage_high": "{nodeMetric} at {nowPct}%, not enough to alert",
  "watch.node_condition": "The node reports {condition}, not enough to alert",
  "watch.memory_near": "Container {container} has been at about {usedPct}% of its memory limit for over {forSeconds}: limit {limitBytes}, {leftBytes} left, no longer rising",
  "watch.memory_near_rising": "Container {container} has been close to its memory limit for over {forSeconds} and is still rising: {usedPct}% used, limit {limitBytes}, {leftBytes} left",
  "watch.memory_near_more": "{count} {count|container|containers} in all {count|is|are} this close to the limit; the capacity page lists them",
  "watch.slo_below": "{availability}% available, target {target}% ({span})",
  "watch.slo_budget": "Availability is just below target, no error budget left ({span})",
  "watch.slo_slow": "Latency misses its target: P95 {p95Ms}, {overMs} slower than the {targetMs} target ({span})",
};

export const watchNodeMetricsEn: Record<string, string> = {
  cpu_usage: "CPU use", memory_usage: "Memory use", disk_usage: "Disk use",
  psi_cpu: "Time spent waiting for CPU", psi_memory: "Time spent waiting for memory", psi_io: "Time spent waiting for disk",
};
