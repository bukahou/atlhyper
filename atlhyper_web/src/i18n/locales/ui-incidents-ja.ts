/**
 * インシデント（一覧と 1 件）の日本語文言。形は ui-incidents-zh.ts と同じ。
 */
import type { incidentsZh } from "./ui-incidents-zh";

export const incidentsJa: typeof incidentsZh = {
  crumb: "インシデント",
  title: "インシデント",
  desc: "システムが見つけた異常。同じ主体のものは 1 件にまとめます。1 件ごとに 1 ページで説明します。",
  filters: { all: "すべて", active: "進行中", recovered: "回復済み" },
  stats: {
    active: "進行中",
    activeNone: "なし",
    last7d: "直近 7 日",
    severe: "重大 {n} 件",
    mttr: "平均回復時間",
    mttrPrev: "前週 {m} 分",
    mttrNone: "直近 7 日に回復したインシデントはありません",
    top: "最も多い主体",
    topNote: "30 日で {n} 回",
    unit: "件",
    minutes: "分",
    none: "—",
  },
  daily: { title: "直近 7 日", sub: "日ごとのインシデント数", warning: "警告", critical: "重大", empty: "直近 7 日にインシデントはありません。" },
  recurring: { title: "繰り返し起きているもの", sub: "30 日で最も多い主体", times: "30 日で {n} 回", empty: "30 日で繰り返し起きている主体はありません。" },
  table: { loaded: "{total} 件中 {n} 件を表示", more: "さらに {n} 件読み込む", title: "すべてのインシデント", hint: "開始時刻順", incident: "インシデント", severity: "深刻度", started: "開始", duration: "継続", risk: "ピークリスク", empty: "インシデントはありません。" },
  severity: { critical: "重大", high: "高", medium: "中", low: "低" },
  state: { warning: "進行中", incident: "進行中", recovery: "回復観察中", stable: "回復済み", healthy: "回復済み" },
  subjectType: { deployment: "Deployment", statefulset: "StatefulSet", daemonset: "DaemonSet", job: "Job", cronjob: "CronJob", pod: "Pod", service: "サービス", node: "ノード", ingress: "入口" },
  detail: { notFound: "このインシデントは見つかりません（保存期間を過ぎた可能性があります）。" },
  chain: {
    title: "障害チェーン",
    sub: "1 行がインシデントの 1 メンバーで、時間軸は共通です。赤はその段で問題が始まった後",
    propagation: "最初に問題が出た段から最後の段まで {d}",
    root: "発生源",
    after: "{d} 後",
    noSignal: "異常シグナルなし",
    onsetAt: "{time} 開始",
    metric: { "service.p95": "P95 レイテンシ", "node.memory": "メモリ使用率" },
    reason: { no_pod_metrics: "Pod のリソース履歴はまだ収集していません", no_series: "この種類のメンバーには描ける系列がまだありません", out_of_window: "直近 1 時間より前のインシデントのため、系列は別途取得が必要です" },
    legend: { onset: "問題が始まった後", prop: "各段の開始時刻を時間順につないだ線", mark: "K8s イベント" },
    mark: { oom_killed: "メモリ超過で終了", killed: "終了", backoff: "再起動バックオフ", unhealthy: "ヘルスチェック失敗" },
    empty: "このインシデントにはチェーンに並べられるメンバー（サービス・Pod・ノード）がありません。",
    delay: { s: "{n} 秒", ms: "{m} 分 {s} 秒", m: "{m} 分", h: "{h} 時間 {m} 分" },
  },
  duration: { s: "{n} 秒", m: "{n} 分", h: "{h} 時間 {m} 分", d: "{d} 日 {h} 時間" },
};
