/**
 * 画面の外枠（ナビゲーション・上部バー・アカウントメニュー）の日本語文言。形は ui-shell-zh.ts と同じ。
 */
import type { shellZh } from "./ui-shell-zh";

export const shellJa: typeof shellZh = {
  navLabel: "ページ",
  ask: "AtlHyper に聞く",
  navGroups: { apps: "アプリ", machines: "マシン" },
  nav: { home: "概要", incidents: "インシデント", changes: "変更", map: "依存関係図", services: "サービス", middleware: "ミドルウェア", errors: "エラー", aiApps: "AI アプリ", infra: "ノードとマシン", workloads: "ワークロード", capacity: "容量", logs: "ログ", traces: "トレース", slo: "SLO" },
  threads: "調査",
  newThread: "+ 新規",
  skipToContent: "本文へ移動",
  activeUnknown: "進行中のインシデント数を取得できませんでした",
  threadsFailed: "最近の調査を取得できませんでした",
  askNeedsLevel: "質問するには{need}が必要です",
  kit: "デザインガイド",
  devOnly: "開発用",
  settings: "設定",
  guestMark: "ゲ",
  notLoggedIn: "未ログイン",
  noCluster: "クラスターなし",
  clusterCounts: "ノード {nodes} 台 · Pod {pods} 個",
  menu: "メニュー",
  live: "リアルタイム · {ago}に更新",
  liveUnknown: "更新状況は不明",
  liveNever: "まだデータがありません",
  clockAhead: "データの時刻が未来です · 時計のずれ",
  staleAgo: "データが古い · {ago}",
  range: "期間",
  ranges: { "15m": "15 分", "1h": "1 時間", "24h": "24 時間", "7d": "7 日", "90d": "90 日", "1y": "1 年" },
  rangeCustom: "カスタム",
  rangeCustomValue: "{from} – {to}",
  searchOrAsk: "検索または質問",
  notifications: "通知",
};
