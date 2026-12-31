/** ノードとマシンのページの「何が使っているか」。形は ui-who-uses-zh.ts と同じ */
import type { whoUsesZh } from "./ui-who-uses-zh";

export const whoUsesJa: typeof whoUsesZh = {
  title: "何が使っているか",
  now: "現在",
  average: "この期間の平均",
  last: "最後に届いた値、{time}",
  then: "{time} の時点",
  nothingThen: "{time} のデータはありません",
  backNow: "現在に戻る",
  backAverage: "平均に戻る",
  most: { cpu: "CPU の使用が多い順", memory: "メモリの使用が多い順", disk: "ディスクの読み書きが多い順" },
  each: { cpu: "プログラムごとの CPU", memory: "プログラムごとのメモリ", disk: "プログラムごとのディスク読み書き", read: "プログラムごとのディスク読み取り", write: "プログラムごとのディスク書き込み" },
  shows: { cpu: "CPU", memory: "メモリ", disk: "ディスク" },
  parts: { label: "表示する項目", disk: "読み書き", read: "読み", write: "書き" },
  hint: "グラフの一点を指すと、上の順位がその時点のものになります。クリックするとその時点で止まります。",
  named: { pods: "すべての Pod", other: "その他", session: "ログイン後に動いているその他のプログラム" },
  kinds: { service: "サービス", timer: "定期実行", session: "ログイン後に実行", container: "コンテナ" },
  inside: "{unit} の中",
  notCounted: { cpu: "このマシンの OS はプログラムごとの CPU を記録していません。", memory: "このマシンの OS はプログラムごとのメモリを記録していません。", disk: "このマシンの OS はプログラムごとの読み書きを記録していません。" },
  update: "更新へ",
  incident: {
    peak: {
      cpu: "始まったころ、{host} の CPU は {total} まで使われていました", memory: "始まったころ、{host} のメモリは {total} まで使われていました",
      disk: "始まったころ、{host} のディスクの読み書きは {total} でした", read: "始まったころ、{host} のディスクの読み取りは {total} でした", write: "始まったころ、{host} のディスクの書き込みは {total} でした",
    },
    before: "始まる前の 1 時間、{host} のディスクの書き込みは平均 {total} でした",
    mostly: "。主に {who}。",
    spread: "。とくに多いプログラムはありません。",
    one: "{name}（{amount}）",
    idle: { peak: "始まったころ、{host} ではほとんど何も使われていませんでした。", before: "始まる前の 1 時間、{host} ではディスクへの書き込みがほとんどありませんでした。" },
    unknown: "始まったころに {host} で何が使っていたかはわかりません。{why}",
    failed: "今回は取得できませんでした。しばらくしてからもう一度見てください。",
    see: "そのときの {host} を見る",
  },
  states: {
    agent_old: "このマシンの Agent が古いままです。更新すると、プログラムごとの使用量が見えるようになります。",
    agent_old_node: "このノードの Agent が古いままです。この環境のインストールパッケージを更新すると、プログラムごとの使用量が見えるようになります。",
    station_old: "この環境の Station が古いままです。インストールパッケージを更新すると、プログラムごとの使用量が見えるようになります。",
    not_on_mac: "Mac ではプログラムごとの使用量はまだ見られません。",
    no_data: "この期間、このマシンからは何も届いていません。",
  },
};
