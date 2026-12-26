/**
 * Pod のリソース推移（サービス詳細の「Pod リソース」2 枚のグラフ、リソースのドロワーで 1 つの Pod の 2 枚のグラフ）の日本語文言。形は ui-podseries-zh.ts と同じ。
 */
import type { podSeriesZh } from "./ui-podseries-zh";

export const podSeriesJa: typeof podSeriesZh = {
  cpu: "Pod CPU",
  memory: "Pod メモリ",
  sub: "最も高い Pod · 平均 {avg}",
  subStale: "最も高い Pod · データは {time} で止まっています",
  limit: "上限 {value}",
  noLimit: "上限なし",
  empty: "この期間の Pod のリソースデータはありません（コレクターの kubelet 統計）。",
  noWorkload: "このサービスのワークロードを特定できないため、Pod のリソースを取得できません。",
  cores: "{n} コア",
  drawerTitle: "リソース推移",
  podStale: "データは {time} で止まっています",
  limitShare: "上限の {pct}%",
  podEmpty: "この期間、この Pod のリソースデータはありません（コレクターの kubelet 統計）。",
  throttleHigh: "コンテナ {name} は頻繁にスロットリングされています：{pct}% の時間枠で CPU の上限を使い切り、待たされました。",
  throttleSome: "コンテナ {name} はときどきスロットリングされています：{pct}% の時間枠で CPU の上限を使い切り、待たされました。",
  throttleWorst: "最も多い Pod は {pod} の {pct}% です。",
  throttleNone: "スロットリングはありません。",
  throttleNoLimit: "CPU の上限が設定されていないため、スロットリングは起きません。",
  throttleNoData: "スロットリングされたかどうかのデータがありません。",
  throttleMissing: "コンテナ {names} は、スロットリングされたかどうかのデータがありません。",
  throttleFailed: "スロットリングの状況は今回取得できませんでした。",
};
