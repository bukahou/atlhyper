/**
 * クイック移動と検索の日本語文言。形は ui-palette-zh.ts と同じ。
 */
import type { paletteZh } from "./ui-palette-zh";

export const paletteJa: typeof paletteZh = {
  placeholder: "対象・ページを検索、または質問をそのまま入力",
  groupAsk: "AtlHyper に質問",
  groupPages: "移動",
  groupEntities: "対象",
  askNew: "新しい調査",
  askHint: "AtlHyper に質問する",
  page: "ページ",
  searching: "検索中……",
  searchFailed: "検索に失敗しました。しばらくしてから再試行してください",
  searchNone: "一致するオブジェクトはありません",
  searchTooLong: "検索語が長すぎます。短くしてください",
  searchPartial: "{what}は一時的に検索できませんでした（読み込み失敗）。ほかの結果はそのまま表示しています",
  searchSources: { resources: "クラスタのリソース", incidents: "インシデント", errors: "エラー" } as Record<string, string>,
  more: "ほかにもあります。もう少し具体的に入力してください",
  subtitle: {
    service: "サービス · {namespace}",
    pod: "Pod · {namespace} · {status}",
    node: "ノード",
    nodeNotReady: "ノード · 準備完了ではありません",
    workload: "{kind} · {namespace}",
    middleware: "{kind} · {namespace}",
    ingress: "入口ドメイン",
    incident: "インシデント · {state}",
    incidentPlanned: "インシデント · {state} · 計画内",
    error: "エラー · {service} · {operation}",
    errorCall: "エラー · {service} · 外部呼び出し（パスを見るにはより高い権限が必要です）",
  },
};
