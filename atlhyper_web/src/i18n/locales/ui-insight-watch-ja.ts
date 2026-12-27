// 総覧「確認しておきたいもの」の各行（コードはマスターの insight/codes_watch.go）
export const watchCodesJa = {
  "watch.anomaly": "{signal}。アラートを出すほどではありません",
  "watch.goroutines": "ゴルーチン（スレッド）{now} 個、普段は {usual} 個ほど。アラートを出すほどではありません",
  "watch.heap": "ヒープ {nowBytes}、普段は {usualBytes} ほど。アラートを出すほどではありません",
  "watch.pool": "{count} 個の DB コネクションプールが埋まっています。アラートを出すほどではありません",
  "watch.slo_below": "可用性 {availability}%、目標 {target}%（{span}）",
  "watch.slo_budget": "可用性が目標をわずかに下回り、エラーバジェットを使い切りました（{span}）",
  "watch.slo_slow": "レイテンシーが目標未達：P95 {p95Ms}、目標 {targetMs} より {overMs} 遅い（{span}）",
};
