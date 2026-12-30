/** 外面的机器的日志的日文文案。中文在 ui-machine-logs-zh.ts。 */
import type { machineLogsZh } from "./ui-machine-logs-zh";

export const machineLogsJa: typeof machineLogsZh = {
  of: { label: "どこのログを見るか", cluster: "クラスター内のアプリ", machine: "マシン {name}", failed: "クラスター外のマシンの一覧を取得できませんでした" },
  desc: "{name} のログ：システムログ、Docker コンテナ、指定したファイル。クラスターの外にあるため、サービス名とトレースはありません。",
  sources: { journal: "システムログ", container: "Docker コンテナ", file: "ログファイル" },
  all: "すべて",
  identifier: "プログラム",
  stream: "出力",
  open: "ログを見る",
  refresh: "更新",
  shown: "{to} まで合計 {n} 件",
  dropped: "直近 1 時間に {n} 行（{size}）を保存していません。1 台につき 1 分あたり {limit} までです。",
  recent: {
    title: "最近のエラーログ",
    count: "24 時間で {n} 件",
    all: "すべてのログを見る",
    empty: "24 時間以内にエラーログはありません。",
    off: "このマシンではログを収集していません。「集めるものを変更」で追加し、コマンドをもう一度実行してください。",
  },
};
