/**
 * サービス詳細「プロファイル」タブの日本語文言。中国語は ui-profiles-zh.ts。
 */
import type { UiTranslations } from "@/types/i18n-ui";

export const profilesJa: UiTranslations["profiles"] = {
  tab: "プロファイル",
  capture: "プロファイルを取得",
  kinds: { cpu: "CPU 時間", heap: "メモリを使っているもの", goroutine: "ゴルーチンが止まっている場所" },
  kindShort: { cpu: "CPU", heap: "ヒープ", goroutine: "ゴルーチン" },
  flameTitle: { cpu: "CPU 時間の使われ方", heap: "メモリを使っているもの", goroutine: "ゴルーチンが止まっている場所" },
  topTitle: { cpu: "多くを占めるもの", heap: "多くを占めるもの", goroutine: "多く止まっている場所" },
  topCols: { what: "処理内容", whatBlocked: "止まっている場所", value: "割合" },
  capturedBy: "{time} · {pod} · {who}",
  capturedFor: "{s} 秒間取得",
  byPlan: "AtlHyper の提案、プラン {id}",
  legend: { own: "自前のコード", lib: "ライブラリとランタイム", blocked: "止まっている場所", hint: "上から下へ呼び出し関係を表します。幅が広いほど多くを占めます。マウスを重ねると値を表示します。" },
  other: "その他",
  share: "全体に占める割合",
  labels: {
    "profile.idle_conns": "アイドル接続（次のリクエスト待ち）",
    "profile.runtime_bg": "ランタイムのバックグラウンド処理",
    "profile.telemetry": "トレースとメトリクスの送信",
  },
  notes: {
    "profile.blocked_on_db": "{count} 個のゴルーチンがデータベース呼び出しで止まっています（{pct}%）。",
    "profile.blocked_most": "最も多く止まっているのは {function} です：{count} 個（{pct}%）。",
    "profile.top_own": "最も多くを占めるのは自前のコード {function} です（{pct}%）。",
    "profile.top_lib": "最も多くを占めるのはライブラリの {function} です（{pct}%）。自前のコードは主因ではありません。",
  },
  listFailed: "取得済みのプロファイルを読み込めませんでした",
  noneYet: "このサービスはまだプロファイルを取得していません。",
  lockedLine: "プロファイルの結論とフレームグラフには関数名やコードの構造が含まれます。{lock}。",
  history: "取得履歴",
  historyAside: "結果は 30 日間保存します",
  units: { goroutines: "{n} 個", bytes: "{n}", nanoseconds: "{n}" },
  notInstrumented: "このサービスはプロファイルを取得できません",
  reasons: {
    no_pods: "このサービスの Pod を特定できません。直近 7 日間のトレースに Deployment の記録がなく、同名の K8s Service やワークロードもありません。",
    no_pprof_port: "このサービスの Pod はプロファイル用ポートを開いていません。",
  },
  howTo: "Go のサービスで net/http/pprof を導入し、別ポートで /debug/pprof/ を提供して、コンテナのそのポートに {port} という名前を付けてください。対象の名前空間に受信のネットワークポリシーがある場合は、AtlHyper の Station にこのポートを開放してください。",
  modal: {
    title: "プロファイルを取得",
    pod: "Pod",
    kind: "見る内容",
    seconds: "取得時間",
    secondsN: "{n} 秒",
    what: "何が起きるか：Station がこの Pod のプロファイル用ポートに直接接続してデータを 1 回取得します。サービスはそのまま動き続けます。CPU プロファイルの間はわずかな追加負荷があります。",
    submit: "取得を開始",
    running: "取得中…",
    failed: "取得できませんでした：{reason}",
    reasonsFailed: {
      invalid_params: "この Pod は取得できないか、パラメーターが正しくありません",
      upstream_unavailable: "プロファイル用ポートに接続できないか、タイムアウトしました",
    },
    done: "取得しました",
  },
};
