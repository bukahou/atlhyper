/**
 * ログページの日本語文言。形は ui-logs-zh.ts と同じ。
 */
import type { logsZh } from "./ui-logs-zh";

export const logsJa: typeof logsZh = {
  crumb: "ログ",
  title: "ログ",
  search: "キーワードで検索（Enter で確定）",
  searchLocked: "キーワード検索には{need}が必要です",
  ask: "AtlHyper に探してもらう",
  topErrors: { title: "最も多いエラー", all: "全 {n} 種類", failed: "最も多いエラーを取得できませんでした" },
  filters: { level: "レベル", service: "サービス", namespace: "名前空間", chip: "{label}：{value}", searchChip: "“{q}”" },
  chart: { drag: "ドラッグでその範囲だけ表示", bar: "{at} · {n} 件", barWithErrors: "{at} · {n} 件、うちエラー {errors} 件", title: "時間帯ごとのログ件数", empty: "この時間範囲にログはありません。", oldAgent: "このクラスターの Station または v3 の Agent は古いバージョンのため、レベル別の集計がありません。" },
  levelAll: "すべて",
  sources: { app: "アプリ", container: "コンテナ出力" } as Record<string, string>,
  levels: { error: "エラー", warn: "警告", info: "情報", other: "その他" },
  compare: "比較 · {service} の P95 レイテンシ（同じ時間帯）",
  facets: { services: "サービス", namespaces: "名前空間", sources: "ソース", none: "ありません。" },
  list: {
    title: "ログ",
    hint: "新しいものが上 · 行をクリックで展開",
    more: "さらに前を読み込む",
    empty: "この時間範囲に条件に合うログはありません。",
    containerHidden: "ほかにコンテナログが {n} 件ありますが、表示していません。本文の閲覧には{need}が必要です。",
    containerNotSearched: "コンテナログは検索していません（この時間範囲に {n} 件）。本文の閲覧には{need}が必要です。",
    latest: "最新の {count} 件 · 行をクリックで展開",
    shownUntil: "{to} までの全 {total} 件中 {count} 件を表示",
    paused: "自動更新を一時停止中：行を開いたり過去を読み込んだりしている間は {to} までのログで止め、新しいログに押し出されません。",
    resume: "最新に戻る",
    capped: "さかのぼれるのは {max} 件までです。それより前は時間範囲を狭めるか絞り込んでください。",
  },
  fields: { level: "レベル", machine: "クラスター外のマシン", service: "サービス", namespace: "名前空間", pod: "Pod", container: "コンテナ", time: "時刻", timeUtc: "時刻（UTC 原文）", scope: "発生元", trace: "属するリクエスト", attributes: "フィールド" },
};
