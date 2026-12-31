/**
 * 90 日・1 年の履歴（ノード・マシン・サービス）の日本語文言。形は ui-history-zh.ts と同じ。
 */
import type { historyZh } from "./ui-history-zh";

export const historyJa: typeof historyZh = {
  machine: { day: "1 点が 1 日分です。線は平均、薄い帯はその日の最低から最高まで。", hour: "1 点が 1 時間分です。線は平均、薄い帯はその 1 時間の最低から最高まで。" },
  service: { day: "1 点が 1 日分です。リクエストの薄い帯はその日で最も少ない 1 時間から最も多い 1 時間まで、レイテンシの薄い帯の上端はその日で最も遅い 1 時間です。", hour: "1 点が 1 時間分です。" },
  since: "データがあるのは {time} からで、それより前は保存されていません。",
  near: "選んだ期間にまだ満たないため、グラフは直近 {span}を描いています。",
  none: "この期間に保存されたデータはありません。",
  cell: "{from} からの {span}",
  partial: "データがあるのは {n} 時間分だけ",
  latest: { day: "直近 1 日の平均", hour: "直近 1 時間の平均" },
  average: "平均",
  lowHigh: "最低 {lo}、最高 {hi}",
  between: "{lo} – {hi}",
  titles: { disk: "ディスク読み書き · {device}", mount: "ディスク容量 · {mount}", load: "負荷", requests: "1 時間あたりのリクエスト" },
  size: "全体 {size}",
  requests: "計 {n} 件",
  overall: "期間全体",
  perHour: "平均 毎時 {n} 件",
  fewestMost: "最少の 1 時間 {fewest}、最多 {most}",
  slowest: "最も遅い 1 時間 {time}：{ms}",
  noRequests: "この期間にリクエストはありません。",
  weekOnly: {
    programs: "使用元は 7 日分だけ残しています。ここは直近 7 日です",
    programsGone: "7 日分だけ残しています。この期間のデータはもうありません。",
    overview: "エンドポイントと呼び出しは 7 日分だけ残しています。以下は直近 7 日です。",
    operations: "エンドポイントと呼び出しは 7 日分だけ残しています。ここは直近 7 日です。",
    runtime: "ランタイムは 7 日分だけ残しています。ここは直近 7 日です。",
    from: "エンドポイントと呼び出しは 7 日分だけ残しています。データがあるのは {time} からです。",
  },
};
