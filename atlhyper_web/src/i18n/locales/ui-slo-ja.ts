/**
 * SLO ページの日本語文言。形は ui-slo-zh.ts と同じ。
 */
import type { sloZh } from "./ui-slo-zh";

export const sloJa: typeof sloZh = {
  crumb: "SLO",
  title: "SLO",
  desc: "外部向けの入口ごとに、ユーザーに約束したサービス品質と現在の達成度。",
  window: "集計ウィンドウ：{window}",
  windows: { "1h": "直近 1 時間", "6h": "直近 6 時間", "24h": "直近 24 時間", "3d": "直近 3 日", "7d": "直近 7 日" },
  stats: {
    passing: "達成",
    passingNote: "入口 {total} 個",
    avg: "平均可用性",
    tightest: "バジェットが最も少ない",
    slowest: "最も遅い入口",
    p95Of: "{host} の P95",
    none: "—",
  },
  table: {
    title: "外部向けの入口",
    hint: "{count} 個 · 行をクリックすると下に詳細を表示",
    entry: "入口",
    bars: "直近 7 日",
    bars24h: "直近 24 時間",
    availability: "可用性",
    p95: "P95",
    budget: "エラーバジェット残り",
    empty: "外部向けの入口のデータはまだありません。",
  },
  status: { healthy: "達成", warning: "未達成", critical: "未達成", unknown: "データなし" },
  barsAria: "{host} の直近 7 日間、6 時間ごとの状態",
  detail: {
    through: "経由：{services}",
    budget: "エラーバジェット",
    budgetSub: "このウィンドウでまだ許容できるエラー量。0 になると約束を守れなかったことになります",
    latency: "レイテンシ分布",
    latencySub: "棒 1 本が 1 つの所要時間帯のリクエスト数",
    codes: "レスポンス結果",
    codesSub: "このウィンドウのリクエスト",
    code: { "2xx": "2xx 成功", "3xx": "3xx リダイレクト", "4xx": "4xx リクエスト不正", "5xx": "5xx サーバーエラー" },
    empty: "このウィンドウのデータはありません。",
    le: "{ms} 以内",
  },
  target: {
    edit: "目標を変更",
    title: "{host} の目標",
    availability: "可用性の目標（%）",
    availabilityHint: "例：99.9",
    p95: "P95 レイテンシの目標（ミリ秒）",
    p95Hint: "例：300",
    window: "ローリングウィンドウ",
    days: "{n} 日",
    save: "保存",
    saved: "目標を保存しました。バジェットと状態を再計算します",
    failed: "保存に失敗しました。しばらくしてから再試行してください",
  },
};
