/** クラスター外のマシンで何を集めるかの日本語文言。形は ui-machine-collect-zh.ts と同じ。 */
import type { machineCollectZh } from "./ui-machine-collect-zh";

export const machineCollectJa: typeof machineCollectZh = {
  title: "集めるもの",
  always: "マシンのメトリクスとスクリプト",
  alwaysHint: "CPU、メモリ、ディスク、ネットワーク、温度、systemd タイマーの実行と成否。常に集めます。",
  logs: "システムログ",
  logsHint: "systemd が保存しているもの（journalctl で見えるもの）です。",
  level: { warning: "警告以上", all: "すべて", off: "集めない" },
  docker: "Docker コンテナ（ある場合）",
  dockerHint: "一覧、使用量、停止、ログ。Docker のソケットとログファイルを読むため、root と同じ大きさの権限を渡すことになります。気になる場合は外してください。あとから追加したときは、権限を渡すために、そのマシンでコマンドをもう一度実行する必要があります。Docker 自身が余分に使う分も含めて、メモリ約 {memory} MB が追加で必要です。",
  apps: "アプリのトレース（OpenTelemetry）",
  appsHint: "OpenTelemetry を使うアプリがある場合だけ必要です。このマシンに受け口（4318 と 4317。使用中なら別の番号）を開き、アプリがそこへ送ると、サービス・トレース・エラー・アプリ自身のログが見られます。接続できるのはこのマシンとその上のコンテナだけで、外部には開きません。",
  files: "ほかのログファイル",
  filesHint: "絶対パスを 1 行に 1 つ。* も使えます（例：/var/log/backup/*.log）。収集プログラムは権限の低いユーザーで動きます。読めないものはマシンのページに表示します。",
  problems: {
    file_path: "{path} は使えません。絶対パスで書き、.. は使えず、* はディレクトリの下でだけ使えます。",
    file_not_log: "{path} は使えません。/proc、/sys、/dev の下はログファイルではありません。",
    too_many_files: "ログファイルは 20 件までです。",
    log_level: "システムログのレベルが正しくありません。",
  },
  menu: "集めるものを変更",
  /** 没有权限改的人看到的，代替那个按钮 */
  askCommand: "コマンドは管理者が確認できます。",
  askAdmin: "追加するには管理者に依頼してください。",
  editTitle: "{name} で集めるもの",
  save: "保存",
  savedTitle: "{name} で集めるものを変更しました",
  rerun: "{name} でこのコマンドをもう一度実行すると、新しい設定になります。トークンとアドレスは元のものを使うので、入力は不要です。",
  switching: "コマンドは不要です。{name} が 1 分以内に自分で切り替えます。電源が切れている場合は、起動後に切り替わります。追加の権限が必要なものは、マシンのページに表示し、コマンドもそこに出します。",
  switchingLine: "集めるものを変更したばかりです。{name} が 1 分以内に自分で切り替えるので、コマンドは不要です。それまでは元の設定のままです。",
  permission: "今の選択には {name} に渡した権限が足りないか、不要になった権限があります。コマンドをもう一度実行してください：",
  officialPrograms: "{name} は以前の入れ方（いくつかのプログラムとサービス）のままで、このままでも動きます。コマンドをもう一度実行すると、今の 1 つのプログラムに替わります。メモリが減り、集めるものを変えてもコマンドは不要になります。未送信のデータは引き継ぐので、失われません。",
  outdated: "コマンドの再実行が必要",
  outdatedLine: "集めるものは変更済みですが、{name} でまだコマンドを再実行していないため、今は元の設定のままです：",
  /** 最早那一版装的：没有脚本这几样 */
  oldInstall: "{name} に入っているのは以前の版で、マシンのメトリクスだけです。スクリプト、コンテナ、ログを見るには、コマンドをもう一度実行してください：",
  said: { metrics: "メトリクス、スクリプト", logs: { warning: "システムログ（警告以上）", all: "システムログ（すべて）", off: "" }, docker: "Docker コンテナ", apps: "アプリのトレース", files: "ログファイル {n} 件" },
  unread: {
    timers: { ok: "", missing: "", denied: "systemd タイマーを確認できません：このマシンのシステムバスが読み取りを許可していません。cron で atlhyper-run を付けたものは確認できます", driver: "" },
    logs: { ok: "", missing: "システムログは集められません：このマシンに journalctl がありません", denied: "システムログは集められません：systemd-journal グループでは読めません", driver: "" },
    docker: { ok: "", missing: "コンテナが見つかりません：Docker が動いていないか、入っていません", denied: "コンテナを見られません：Docker のソケットを使える docker グループがありません", driver: "" },
    container_logs: { ok: "", missing: "", denied: "", driver: "コンテナのログは集められません：このマシンの Docker はログをファイルに書いていません（ログドライバーが json-file ではありません）" },
    apps: { ok: "", missing: "", denied: "アプリのトレースを受け取れません：そのマシンで受け口を開けません。4318、14318、24318（または 4317、14317、24317）がすべて使用中です", driver: "" },
    file: { ok: "", missing: "{path}：まだありません。できれば読みます", denied: "{path}：読む権限がありません。ほかのユーザーも読めるようにするか、Debian・Ubuntu では adm グループにしてください", driver: "" },
  },
};
