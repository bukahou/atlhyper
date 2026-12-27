// 总览「值得看一眼」每一行怎么了（代码见主控 insight 的 codes_watch.go；发布之后变差的在 ui-release-after-zh.ts）
export const watchCodesZh = {
  "watch.anomaly": "{signal}，还没到报警的程度",
  "watch.goroutines": "协程（线程）{now} 个，平时 {usual} 个左右，还没到报警的程度",
  "watch.heap": "堆内存 {nowBytes}，平时 {usualBytes}左右，还没到报警的程度",
  "watch.pool": "{count} 个数据库连接池占满了，还没到报警的程度",
  "watch.slo_below": "可用 {availability}%，目标 {target}%（{span}）",
  "watch.slo_budget": "可用率刚好低于目标，错误预算用完了（{span}）",
  "watch.slo_slow": "延迟没达标：P95 {p95Ms}，比目标 {targetMs} 慢 {overMs}（{span}）",
};
