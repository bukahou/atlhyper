/**
 * トレース一覧と 1 本のトレースの日本語文言。形は ui-traces-zh.ts と同じ。
 */
import type { tracesZh } from "./ui-traces-zh";

export const tracesJa: typeof tracesZh = {
  crumb: "トレース",
  title: "トレース",
  desc: "1 つのリクエストがどのサービスを通り、各区間にどれだけ時間がかかったか。",
  filters: {
    service: "サービス",
    duration: "所要時間",
    any: "指定なし",
    over: { "100": "100 ms 以上", "500": "500 ms 以上", "1000": "1 秒以上" },
  },
  stats: {
    requests: "リクエスト数",
    requestsUnit: "件",
    error: "エラー",
    p95: "P95",
    slowest: "最も遅いスパン",
    slowestNote: "時間の {pct}% を占める",
    noSlowest: "呼び出し先なし",
    window: "{service} · この時間範囲",
  },
  scatter: { title: "点 1 つが 1 リクエスト", sub: "上にあるほど遅い。点をクリックするとそのトレースを開きます", subSlowest: "この期間で時間のかかった上位 {count} 件だけを描いています。上にあるほど遅い。点をクリックするとそのトレースを開きます", ok: "成功", error: "エラー" },
  list: {
    title: "リクエスト",
    hint: "遅いものが上",
    time: "時刻",
    operation: "エンドポイント",
    through: "経由",
    throughText: "{services} サービス · {spans} スパン",
    duration: "所要時間",
    ok: "成功",
    error: "エラー",
    empty: "この時間範囲に条件に合うリクエストはありません。",
  },
  overviewEmpty: "この時間範囲にサーバー側のトレースはありません。",
  compare: {
    title: "遅いリクエストと速いリクエストの違い",
    counts: "遅い {slow} 件、速い {fast} 件（遅い = P95 超え）",
    slow: "遅いリクエストに占める割合",
    fast: "速いリクエストに占める割合",
    lowSample: "遅いリクエストが 5 件未満のため、参考程度です。",
    empty: "比べられる遅いリクエストは今はありません。",
  },
  detail: {
    meta: "{time} · 合計 {duration} · {services} サービスを経由、{spans} スパン",
    traceLogs: "このリクエストのログ",
    ask: "AtlHyper に聞く",
    waterfall: "各スパンの所要時間",
    waterfallSub: "インデントは呼び出し関係。スパンをクリックすると詳細を表示",
    oldAgent: "このクラスターの Agent は古いバージョンのため階層がなく、時刻順に並べています。",
    selected: "選択したスパン",
    fields: { operation: "操作", spanName: "スパン名", kind: "種類", service: "サービス", peer: "呼び出し先", rpc: "RPC", start: "開始", startText: "リクエスト開始から {ms}", duration: "所要時間", status: "結果", statusCode: "ステータスコード {code}", db: "データベース", statement: "クエリ", http: "HTTP", error: "エラー", statusMessage: "ステータスメッセージ" },
    kinds: { Server: "リクエスト処理", Client: "外部呼び出し", Internal: "内部処理", Producer: "メッセージ送信", Consumer: "メッセージ受信" },
    ok: "成功",
    failed: "エラー",
    logs: "このリクエストのログ",
    noLogs: "このリクエストのログはありません。",
    notFound: "このトレースが見つかりません（保存期間を過ぎた可能性があります）。",
  },
};
