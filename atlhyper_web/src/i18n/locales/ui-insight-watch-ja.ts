// 総覧「確認しておきたいもの」の各行（コードはマスターの phrases/codes_watch.go）
export const watchCodesJa = {
  "watch.anomaly": "{signal}。アラートを出すほどではありません",
  "watch.goroutines": "ゴルーチン（スレッド）{now} 個、普段は {usual} 個ほど。アラートを出すほどではありません",
  "watch.heap": "ヒープ {nowBytes}、普段は {usualBytes} ほど。アラートを出すほどではありません",
  "watch.pool": "{count} 個の DB コネクションプールが埋まっています。アラートを出すほどではありません",
  "watch.node_usage": "{nodeMetric} {nowPct}%、普段は {usualPct}% ほど。アラートを出すほどではありません",
  "watch.node_usage_high": "{nodeMetric} {nowPct}%。アラートを出すほどではありません",
  "watch.node_condition": "ノードが {condition} を報告しています。アラートを出すほどではありません",
  "watch.memory_near": "コンテナ {container} のメモリが上限の {usedPct}% 前後のまま {forSeconds}以上。上限 {limitBytes}、残り {leftBytes}、増加は止まっています",
  "watch.memory_near_rising": "コンテナ {container} のメモリが上限付近のまま {forSeconds}以上、まだ増加中。使用 {usedPct}%、上限 {limitBytes}、残り {leftBytes}",
  "watch.memory_near_more": "上限付近のコンテナは合計 {count} 個。すべてはキャパシティのページで確認できます",
  "watch.slo_below": "可用性 {availability}%、目標 {target}%（{span}）",
  "watch.slo_budget": "可用性が目標をわずかに下回り、エラーバジェットを使い切りました（{span}）",
  "watch.slo_slow": "レイテンシーが目標未達：P95 {p95Ms}、目標 {targetMs} より {overMs} 遅い（{span}）",
};

export const watchNodeMetricsJa: Record<string, string> = {
  cpu_usage: "CPU 使用率", memory_usage: "メモリ使用率", disk_usage: "ディスク使用率",
  psi_cpu: "CPU 待ちの時間の割合", psi_memory: "メモリ待ちの時間の割合", psi_io: "ディスク待ちの時間の割合",
};
