/**
 * 調査（AtlHyper への質問）の日本語文言。形は ui-ask-zh.ts と同じ。
 */
import type { askZh } from "./ui-ask-zh";

export const askJa: typeof askZh = {
  crumb: "調査",
  aitag: "AtlHyper",
  title: "何を調べますか？",
  desc: "一文で質問してください。メトリクス、トレース、ログ、K8s イベントを調べ、結論と根拠をまとめて返します。",
  placeholder: "例：「checkout が遅くなったのはなぜ？」",
  followUp: "続けて質問できます。例：「どう対処すればいい？」",
  send: "送信",
  stop: "停止",
  recent: "最近の調査",
  recentMeta: "{time} · メッセージ {n} 件",
  noRecent: "まだ調査していません。",
  notReady: "AI がまだ設定されていません（対話にモデルが割り当てられていません）。先に設定してください。",
  settings: "設定へ",
  suggestions: [
    { icon: "alert", q: "いま注意すべきことは？", sub: "リスクの高いエンティティと進行中のインシデントを見る" },
    { icon: "clock", q: "過去 24 時間に何があった？", sub: "インシデントと対応を時系列で並べる" },
    { icon: "server", q: "一番余裕がないノードは？", sub: "CPU・メモリ・ディスク・温度を見る" },
    { icon: "gauge", q: "今週のエラーバジェットはあとどれくらい？", sub: "入口ごとに可用性と残りを計算する" },
  ],
  figure: {
    chain: "障害チェーン",
    openIncident: "インシデントを開く →",
    trace: "トレース 1 件 · {n} スパン · 合計 {d}",
    openTrace: "このトレースを開く →",
    series: "{name} · {metric}",
    open: "開く →",
    empty: "この期間のデータはありません。",
    metrics: { "node.memory": "メモリ使用率", "node.cpu": "CPU 使用率", "service.p95": "P95 レイテンシ" },
  },
  thread: {
    meta: "{time} · {n} か所のデータを確認",
    metaNoTools: "{time}",
    steps: "{n} か所のデータを確認",
    running: "調査中…",
    failed: "実行に失敗",
    answer: "結論",
    stopped: "生成を停止しました。",
    notFound: "この調査は見つかりません。",
    usage: "{rounds} ラウンド · 照会 {tools} 回 · {tokens} tokens",
    refs: "参照したデータ",
    refsNote: "回答が終わった時点の値",
    refMetrics: { "service.p95": "P95 レイテンシ", "node.memory": "メモリ", "pod.status": "状態", "pod.memory": "メモリ", "deployment.ready": "利用可能なレプリカ", "incident.state": "インシデント" },
    refPod: "{status} · 再起動 {n} 回",
    refReady: "{n} / {of}",
    youCan: "次にできること",
    actions: { review_plan: "プランを確認して承認", view_chain: "障害チェーンを見る", scale: "レプリカ数を変更 · {ref}" },
  },
};
