/**
 * 書き込み操作のダイアログの日本語文言。形は ui-ops-zh.ts と同じ。
 */
import type { opsZh } from "./ui-ops-zh";

export const opsJa: typeof opsZh = {
  actions: { scale: "レプリカ数を変更", restart: "再起動", image: "イメージを変更", restartPod: "Pod を再起動", logs: "コンテナのログを見る", cordon: "スケジュールを停止", uncordon: "スケジュールを再開" },
  confirm: { scale: "変更", restart: "再起動", image: "変更", restartPod: "再起動", cordon: "停止", uncordon: "再開" },
  what: {
    scale: "何が起きるか：増やすと新しい Pod が起動し、減らすと余分な Pod が停止します。動いている Pod には影響しません。",
    restart: "何が起きるか：ローリングアップデートの設定に従って Pod が 1 つずつ新しいものに入れ替わります。サービスは止まりません。",
    image: "何が起きるか：ローリングアップデートの設定に従って Pod を順に入れ替えます。新しいバージョンが起動しない場合、古いものは削除されません。",
    restartPod: "何が起きるか：この Pod が削除され、コントローラーがあればすぐに新しい Pod が作られます。",
    cordon: "何が起きるか：新しい Pod はこのノードにスケジュールされなくなります。既存の Pod には影響せず、移動は手動です。いつでも解除できます。",
    uncordon: "何が起きるか：このノードが再び新しい Pod を受け付けます。",
  },
  facts: {
    "preview.replicas_now": "現在 {value} 個のうち {ready} 個が準備完了",
    "preview.pods_on_node": "ノード上で {count} 個の Pod が動いています",
    "preview.owner": "{kindName} {name} に属しています",
  },
  warnings: {
    "preview.only_instance": "{kindName} {name} の唯一のインスタンスです。再起動中はこのサービスが使えません。",
    "preview.no_owner": "コントローラーがないため、削除すると作り直されません。",
    "preview.not_ready": "現在 {value} 個のうち {ready} 個しか準備完了していません。今操作すると状況が悪化するかもしれません。",
    "preview.already_cordoned": "このノードはすでにスケジュール停止中です。",
    "preview.not_cordoned": "このノードはスケジュール停止中ではありません。",
  },
  failed: {
    invalid: "この操作は受け付けられませんでした（パラメーターが正しくないか、このオブジェクトでは使えません）。",
    offline: "クラスターが現在コマンドを受け取れません（オフライン、またはコマンドを送信できませんでした）。しばらくしてから再試行してください。",
    timeout: "タイムアウトしました。しばらくしてから再試行してください。",
    forbidden: "この操作をする権限がありません。",
    unknown: "送信できませんでした。",
    agentForbidden: "Agent のサービスアカウントにこの操作の K8s 権限がありません。",
    agentTimeout: "Agent の実行がタイムアウトしました。しばらくしてから再試行してください。",
    agentUnavailable: "Agent が読み取り先に接続できません。しばらくしてから再試行してください。",
    agentRejected: "Agent が実行を拒否しました（送信元または対象が許可範囲外です）。",
    agentFailed: "Agent の実行に失敗しました。",
  },
  argo: {
    selfHeal: "Argo アプリ {app} の管理対象で、自動修復が有効です。ここで変えてもすぐに git の内容に戻されます。残すには git で変更してください。",
    autoSync: "Argo アプリ {app} の管理対象で、自動同期が有効です。git に新しいコミットが入るたびに同期され、ここでの変更は git の内容に戻されます。残すには git で変更してください。",
    reverted: "Argo アプリ {app} の管理対象で、自動同期は無効です。ここでの変更はそのまま反映されますが、次の同期で git の内容に戻ります。",
    unknown: "Argo アプリ {app} の管理対象ですが、同期ポリシーを読めません。ここでの変更は戻される可能性があります。",
    unaffected: "Argo アプリ {app} の管理対象です。この操作は git のマニフェストを変えないため、戻されません。",
    whereRepo: "git で変更する箇所（{repo} の {path}）：",
    where: "git で変更する箇所：",
  },
  previewLoading: "現在の状態を取得しています……",
  previewFailed: "現在の状態を取得できませんでした。実行はできます。",
  fields: { replicas: "レプリカ数", container: "コンテナ", image: "新しいイメージ", imageNow: "現在は {image}", replicasHint: "0 以上の整数" },
  done: {
    scale: "送信しました：{name} のレプリカ数を {n} に",
    restart: "送信しました：{name} をローリング再起動",
    image: "送信しました：{container} のイメージを {image} に",
    restartPod: "送信しました：{name} を再起動",
    cordon: "送信しました：{name} は新しい Pod を受け付けません",
    uncordon: "送信しました：{name} は再び新しい Pod を受け付けます",
  },
  logs: {
    title: "コンテナのログ · {pod}",
    tail: "最新 {n} 行",
    note: "コンテナのログの閲覧は監査に記録されます。ログはここに表示するだけで保存しません。",
    empty: "ログの出力はありません。",
    loading: "ノードから読み込んでいます……",
    failed: "ログを読めませんでした：{reason}",
    container: "コンテナ",
    current: "今回の実行",
    previous: "前回の実行",
    noPrevious: "このコンテナは再起動していないため、前回の実行のログはありません",
  },
};
