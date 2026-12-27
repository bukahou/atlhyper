// Overview, "worth a look": what is off in each row (codes in the Master’s insight/codes_watch.go)
export const watchCodesEn = {
  "watch.anomaly": "{signal}, not enough to alert",
  "watch.goroutines": "{now} goroutines (threads), usually about {usual}, not enough to alert",
  "watch.heap": "Heap at {nowBytes}, usually about {usualBytes}, not enough to alert",
  "watch.pool": "{count} {count|database connection pool is|database connection pools are} full, not enough to alert",
  "watch.slo_below": "{availability}% available, target {target}% ({span})",
  "watch.slo_budget": "Availability is just below target, no error budget left ({span})",
  "watch.slo_slow": "Latency misses its target: P95 {p95Ms}, {overMs} slower than the {targetMs} target ({span})",
};
