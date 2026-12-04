/**
 * Pod のリソース推移（サービス詳細の「Pod リソース」2 枚のグラフ）の日本語文言。形は ui-podseries-zh.ts と同じ。
 */
import type { podSeriesZh } from "./ui-podseries-zh";

export const podSeriesJa: typeof podSeriesZh = {
  cpu: "Pod CPU",
  memory: "Pod メモリ",
  sub: "最も高い Pod · 平均 {avg}",
  subStale: "最も高い Pod · データは {time} で止まっています",
  limit: "上限 {value}",
  noLimit: "上限なし",
  empty: "直近 1 時間の Pod のリソースデータはありません（コレクターの kubelet 統計）。",
  noWorkload: "このサービスのワークロードを特定できないため、Pod のリソースを取得できません。",
  cores: "コア",
};
