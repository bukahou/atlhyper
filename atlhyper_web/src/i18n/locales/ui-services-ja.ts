/**
 * サービス（一覧、依存関係図、サービス詳細）の日本語文言。形は ui-services-zh.ts と同じ。
 */
import type { servicesZh } from "./ui-services-zh";

export const servicesJa: typeof servicesZh = {
  crumb: "サービス",
  title: "サービス",
  desc: "{count} 個のサービス。リクエスト数・エラー率・レイテンシはトレースデータから。",
  all: "すべて",
  list: "一覧",
  map: "依存関係図",
  tableTitle: "すべてのサービス",
  sortHint: "影響の大きい順",
  empty: "このクラスターにはまだトレースデータがありません。",
  noMatch: "この名前空間にはサービスがありません。",
  cols: { service: "サービス", namespace: "名前空間", rps: "リクエスト数", error: "エラー率", p50: "P50", p95: "P95", p99: "P99", pods: "Pod" },
  status: { slow: "遅延", affected: "影響あり", ok: "正常", unknown: "不明" },
  units: { perSec: "{n}/秒", ms: "{n} ms", s: "{n} 秒" },
};
