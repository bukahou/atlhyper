/**
 * 概要（新画面のホーム）の日本語文言。形は ui-home-zh.ts と同じ。
 */
import type { homeZh } from "./ui-home-zh";

export const homeJa: typeof homeZh = {
  crumb: "概要",
  aitag: "AtlHyper ブリーフ",
  anomaliesMore: "ほか {n} 件",
  generated: "{time} 作成",
  dayZone: "「直近 7 日」は {tz} の日付で区切り",
  basisLead: "根拠",
  basis: { traces: "トレース", metrics: "メトリクス", logs: "ログ", k8s_events: "K8s イベント" },
  pill: { clearing: "低下済み・確認中", incident: "インシデント進行中 · {d} 継続", incidentNoSince: "インシデント進行中", calm: "すべて正常 · インシデントなしで {d} 経過", calmNoSince: "すべて正常", learning: "監視を始めたばかり", watch: "要注意 · インシデントなしで {d} 経過", watchNoSince: "要注意", unknown: "インシデントの集計を読めません", unknownNoSince: "インシデントの集計を読めません" },
  partial: "このブリーフには読めなかった項目があります：{parts}。",
  parts: { signals: "全体のリクエストとレイテンシ", incidents: "インシデントの集計", risk: "リスクスコア", incident_detail: "インシデントの詳細", investigation: "調査結果", slo: "入口の目標達成状況" } as Record<string, string>,
  actions: { viewIncident: "インシデントを見る", incidents: "インシデントを振り返る", ask: "調査を続ける", askCalm: "質問する" },
  askPlaceholder: "AtlHyper に質問（例：「checkout が遅くなったのはなぜ」）。Enter で質問",
  askLocked: "質問するには{need}が必要です",
  chain: { title: "障害はどう伝わったか", sub: "赤い点は各段で問題が始まった時刻", fromRoot: "発生源から最後の段まで" },
  p95: { title: "全体 · P95 レイテンシ", sub: "{window}、各入口のレイテンシ分布を合算して求めた P95", empty: "{window}の入口のレイテンシデータがありません。", filling: "起動したばかりです。グラフのデータは数分でたまります。" },
  win: { last: "直近 {span}", now: "現在の値", m: "{n} 分", h: "{n} 時間", d: "{n} 日", hm: "{h} 時間 {m} 分" },
  kpiWindow: "値は{value} · グラフは{window}",
  loadFailed: "ブリーフィングを取得できませんでした",
  unavailable: "このクラスターにはまだデータがないため、ブリーフを作成できません。",
  kpi: { rps: "入口のリクエスト数", error_rate: "入口のエラー率", p95: "入口の P95 レイテンシ", risk: "リスクスコア" },
  units: { percent: "%", score: "/ 100" },
  services: { title: "サービス", aside: "{n} 個 · すべて →", asidePlain: "すべて →", asideTop: "上位 {shown} 個（全 {n} 個） · すべて →", empty: "{window}のサービスのトレースがありません。" },
  ingress: { title: "外部向けの入口", aside: "{n} 個 · SLO →", asidePlain: "SLO →", empty: "入口の SLO データがまだありません。", rest: "ほか {n} 個", quiet: "{n} 個は目標期間内にリクエストなし", sep: "、", window: "達成は目標期間（{target}）で判定 · 帯は{bars}" },
  nodes: { title: "ノード", aside: "{n} 台 · インフラ →", asideTop: "{shown} 台を表示（全 {n} 台） · インフラ →", asidePlain: "インフラ →", cpu: "CPU", mem: "メモリ", disk: "ディスク", temp: "CPU {n} °C", pods: "Pod {n} 個", empty: "ノードのメトリクスがまだありません。" },
  logs: { title: "ログ", aside: "ログ →", total: "{window} {n} 件", errors: "うちエラー {n} 件", chart: "グラフは{window}", topError: "{window}で最も多いエラー · {service} · {n} 回", noErrors: "{window}、エラーはありません。", totalFailed: "件数を取得できませんでした", topErrorFailed: "最も多いエラーを取得できませんでした", empty: "最近のログはありません。" },
  incidents: { title: "インシデント", aside: "すべて →", empty: "最近のインシデントはありません。", ongoing: "{d} 継続中", recovered: "{d} 後に回復", window: "期間を問わず、直近に問題が起きた {n} 件" },
  changes: { title: "最近の変更", aside: "すべて →", asideCount: "{window}で {n} 件 · すべて →", empty: "{window}に変更はありません。", emptySince: "変更の記録はありません。このクラスタの監視は {at} に始まったため、それより前の変更は分かりません。" },
};
