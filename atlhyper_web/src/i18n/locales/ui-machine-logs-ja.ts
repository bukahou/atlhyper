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
  /** 只看一个来源、一条都没有时：没有选、收着但没有输出 */
  none: {
    off: { journal: "このマシンではシステムログを収集していません。", container: "このマシンでは Docker を収集していないため、コンテナのログはありません。", file: "このマシンでは収集するログファイルを指定していません。" },
    quiet: "収集していますが、この期間の出力はありません。インストール前のログは後から取り込みません。",
    quietWarnings: "収集していますが、この期間に該当はありません。システムログは警告以上だけを集めているため、正常に終わった実行は残りません。インストール前のログは後から取り込みません。",
  },
  recent: {
    title: "最近のエラーログ",
    count: "24 時間で {n} 件",
    all: "すべてのログを見る",
    empty: "24 時間以内にエラーログはありません。",
    off: "このマシンではログを収集していません。",
  },
};
