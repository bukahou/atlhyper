/** 外面的机器上的 Docker 容器的日文文案。中文在 ui-machine-containers-zh.ts。 */
import type { machineContainersZh } from "./ui-machine-containers-zh";

export const machineContainersJa: typeof machineContainersZh = {
  title: "コンテナ",
  running: "{n} 個が稼働中",
  stopped: "{n} 個が停止",
  cols: { container: "コンテナ", image: "イメージ", cpu: "CPU", memory: "メモリ", restarts: "再起動", state: "状態", more: "" },
  state: { running: "稼働中 · {time}", stopped: "{time}前に停止", unknown: "現在は不明" },
  why: {
    "": "",
    one_off: "compose run で起動した使い切りのもの。停止しても通知しません",
    unnamed: "名前を付けずに起動したもの。停止しても通知しません",
    short: "起動してすぐに停止したため、異常とはみなしません",
    comes_and_goes: "普段から起動と停止を繰り返すため、停止しても通知しません",
    together: "同じグループがまとめて停止したため、異常とはみなしません",
    reboot: "マシンの再起動後に起動していません。通知はしません",
  },
  short: { ok: "稼働なし", off: "収集していません", missing: "Docker なし", denied: "読み取れません", waiting: "—", gone: "Docker を確認できません" },
  line: {
    ok: "",
    off: "このマシンでは Docker を収集していません。「収集する内容を変更」で追加し、コマンドをもう一度実行してください。",
    missing: "インストール時に Docker が動いていないか、入っていませんでした。起動したらコマンドをもう一度実行してください。",
    denied: "このマシンの Docker のソケットを使えないため、コンテナを確認できません。",
    waiting: "コンテナのデータはまだ届いていません。インストール後 1〜2 分で届きます。",
    gone: "Docker のデータが数分間届いていません。Docker が停止している可能性があります。下は最後に確認した内容です。",
  },
  empty: "Docker は動いていますが、コンテナはありません。",
  hint: "停止を知らせるのは、普段ずっと動いているコンテナが 5 分たっても起動せず、削除もされていないときだけです。自分で終了したのか、誰かが止めたのかは、ここからは区別できません。",
  quiet: "通知しない",
  menu: "コンテナ {name} を管理",
  turnQuiet: "このコンテナを通知しない",
  turnLoud: "このコンテナの通知を再開",
  nowQuiet: "{name} が停止しても、ここに表示するだけで通知しません",
  nowLoud: "{name} が停止したら通知します",
};
