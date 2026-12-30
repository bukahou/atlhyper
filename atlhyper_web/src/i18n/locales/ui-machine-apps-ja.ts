/** 外面的机器上的应用：机器页上那张卡片。中文在 ui-machine-apps-zh.ts。 */
import type { machineAppsZh } from "./ui-machine-apps-zh";

export const machineAppsJa: typeof machineAppsZh = {
  title: "アプリ",
  count: "{n} サービス",
  last: "最後のリクエスト",
  alsoOn: "{machines} でも動いています。数値は合計です",
  off: "このマシンではアプリのトレースを受け取っていません。OpenTelemetry を使うアプリがあれば、追加するとサービス・トレース・エラーが見られます。",
  rerun: "追加済みです。このマシンでコマンドをもう一度実行すると受け取りを始めます。",
  switching: "追加済みです。コマンドなしで、1 分以内に受け取りを始めます。",
  notListening: "受け口が開いていないため、アプリからは送れません。",
  empty: "まだ何も届いていません。下のとおりに設定し、アプリにリクエストが来ると、1〜2 分でここに出ます。",
  dropped: {
    traces: "この 1 時間で {n} 件のスパン（{size}）を保存しませんでした。1 台あたり毎分 {limit} までです。リクエスト数は実際より少なく出ます。",
    metrics: "この 1 時間で {n} 件のアプリのメトリクス（{size}）を保存しませんでした。1 台あたり毎分 {limit} までです。",
    logs: "この 1 時間で {n} 件のアプリのログ（{size}）を保存しませんでした。1 台あたり毎分 {limit} までです。",
  },
  how: {
    title: "アプリのつなぎ方",
    any: "標準の OpenTelemetry を使います。専用のものは要りません。アプリに次の環境変数を足してください。サーバーのアドレスもトークンも不要です。",
    plain: "マシンで直接動かしている場合",
    dockerRun: "docker run の場合",
    compose: "Compose の場合",
    firewall: "コンテナからつながらず、このマシンで ufw が有効な場合は、これを許可してください（{address} は Docker がこのマシンに付けたアドレスで、外部向けのアドレスではありません）：",
    noDocker: "Docker が見つからないため、コンテナのアプリからはまだ送れません。",
    grpc: "gRPC を使う場合のポートは {port} です。",
    limit: "1 台あたり毎分およそ {n} スパンまで保存します。超えた分は捨て、件数をここに出します。切断中はこのマシンに最大 150 MB まで溜めます。",
  },
};
