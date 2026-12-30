/**
 * 概要（新画面のホーム）の日本語文言。形は ui-home-zh.ts と同じ。
 */
import type { homeZh } from "./ui-home-zh";

export const homeJa: typeof homeZh = {
  crumb: "概要",
  cut: { title: "最新のデータを取得できず、問題が起きているか分かりません", then: "以下は {at} に取得したものです。" },
  partial: "このブリーフには読めなかった項目があります：{parts}。",
  parts: { signals: "全体のリクエストとレイテンシ", incidents: "インシデントの集計", risk: "リスクスコア", incident_detail: "インシデントの詳細", investigation: "調査結果", slo: "入口の目標達成状況", freshness: "データの鮮度", services: "各サービスの状態" } as Record<string, string>,
  askPlaceholder: "AtlHyper に質問（例：「checkout が遅くなったのはなぜ？」）",
  askPlaceholderNow: "この件について AtlHyper に質問",
  askAbout: "インシデント {id}（{subject}）について：{q}",
  askLocked: "質問するには{need}が必要です",
  watch: { title: "気にしておきたいこと", count: "{n} 件", more: "ほかに {n} 件", missing: "{parts}を取得できませんでした", parts: { services: "リリース後に悪化していないか", risk: "異常シグナル", slo: "公開ドメインの達成状況" } as Record<string, string>, outdated: "最新のデータが届いていないため、ほかに見るべきものがあるか分かりません。" },
  now: {
    pill: { live: "障害発生中 · {d} 経過 · 未復旧", liveNoSince: "障害発生中", clearing: "回復に向かっています · {d} 継続" },
    now: "現在",
    why: "原因",
    todo: "対処",
    causeNone: "まだ調査していません",
    earlier: "{at} の調査結果です。今回の結論はまだありません",
    gap: "不足しているもの：{s}",
    adviceNone: "提案はありません",
    advicePending: "調査が終わると提案が出ます",
    see: "対処方法を見る",
    figure: "{name} · {metric}",
    others: "ほかに {n} 件が同時に発生",
    othersMore: "さらに {n} 件あります。イベントページへ →",
    steps: { together: "{name} など {n} か所が同じ 1 分間に悪化", release: "{name} をリリース", source: "{at} · 発生源", began: "{name} が悪化し始めた", dragged: "{name} も影響を受けた", draggedMore: "{name} など {n} か所も影響を受けた", fine: "影響なし", rest: "ほかの {n} サービス", checked: "{names} は確認済み、影響なし" },
  },
  win: { last: "直近 {span}", now: "現在の値", m: "{n} 分", h: "{n} 時間", d: "{n} 日", hm: "{h} 時間 {m} 分" },
  loadFailed: "ブリーフィングを取得できませんでした",
  unavailable: "このクラスターにはまだデータがないため、ブリーフを作成できません。",
  kpi: { rps: "外部リクエスト", failed: "失敗", p95: "P95" } as Record<string, string>,
  apps: { title: "アプリ", all: "依存マップ →", app: "アプリ", services: "サービス", rps: "リクエスト", status: "状態", unnamed: "その他", fine: "正常", one: "{name} が異常", troubled: "{n} 件が異常", unknown: "まだ判断できない", unsure: "ほか {n} 件はまだ判断できない", counted: "外から来たリクエスト（{names}）、{window}", empty: "{window}、サービスのトレースデータがありません。" },
  machines: { title: "マシン", all: "ノードとマシン →", some: "{n} 台のうち {shown} 台 →", machine: "マシン", memory: "メモリ", disk: "ディスク", outside: "外部", silent: "{at} から応答なし", off: "{at} から停止中", nodesMissing: "K8s ノードの値を取得できませんでした", empty: "マシンの値はまだありません。" },
  recent: { title: "最近起きたこと", all: "すべて →", week: "直近 7 日で {n} 件 · すべて →", empty: "最近は何も起きていません。", over: "{d}後に回復", live: "未回復、{d}経過" },
  changes: { title: "最近の変更", aside: "すべて →", asideCount: "{window}で {n} 件 · すべて →", empty: "{window}に変更はありません。", routineOnly: "{window}はジョブの完了や自動スケールなど通常の動きのみ {n} 件 →", emptySince: "変更の記録はありません。このクラスタの監視は {at} に始まったため、それより前の変更は分かりません。" },
};
