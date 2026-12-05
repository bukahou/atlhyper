/**
 * 概要（新画面のホーム）の日本語文言。形は ui-home-zh.ts と同じ。
 */
import type { homeZh } from "./ui-home-zh";

export const homeJa: typeof homeZh = {
  crumb: "概要",
  aitag: "AtlHyper ブリーフ",
  generated: "{time} 作成",
  basisLead: "根拠",
  basis: { traces: "トレース", metrics: "メトリクス", logs: "ログ", k8s_events: "K8s イベント" },
  pill: { incident: "インシデント進行中 · {d} 継続", incidentNoSince: "インシデント進行中", calm: "すべて正常 · インシデントなしで {d} 経過", calmNoSince: "すべて正常", watch: "要注意 · インシデントなしで {d} 経過", watchNoSince: "要注意", unknown: "インシデントの集計を読めません", unknownNoSince: "インシデントの集計を読めません" },
  partial: "このブリーフには読めなかった項目があります：{parts}。",
  parts: { signals: "全体のリクエストとレイテンシ", incidents: "インシデントの集計", risk: "リスクスコア", incident_detail: "インシデントの詳細", investigation: "調査結果", slo: "入口の目標達成状況" } as Record<string, string>,
  actions: { viewIncident: "インシデントを見る", incidents: "インシデントを振り返る", ask: "調査を続ける", askCalm: "質問する" },
  askPlaceholder: "AtlHyper に質問（例：「checkout が遅くなったのはなぜ」）。Enter で質問",
  askLocked: "質問するには AtlHyper との対話の権限が必要です",
  chain: { title: "障害はどう伝わったか", sub: "赤い点は各段で問題が始まった時刻", fromRoot: "発生源から最後の段まで" },
  p95: { title: "全体 · P95 レイテンシ", sub: "直近 1 時間、各入口のレイテンシ分布を合算して求めた P95", empty: "直近 1 時間の入口のレイテンシデータがありません。" },
  unavailable: "このクラスターにはまだデータがないため、ブリーフを作成できません。",
  kpi: { rps: "入口のリクエスト数", error_rate: "入口のエラー率", p95: "入口の P95 レイテンシ", risk: "リスクスコア" },
  units: { percent: "%", score: "/ 100" },
  services: { title: "サービス", aside: "{n} 個 · すべて →", asideTop: "上位 {shown} 個（全 {n} 個） · すべて →", empty: "直近 15 分間のサービスのトレースがありません。" },
  ingress: { title: "外部向けの入口", aside: "{n} 個 · SLO →", empty: "入口の SLO データがまだありません。" },
  nodes: { title: "ノード", aside: "{n} 台 · インフラ →", cpu: "CPU", mem: "メモリ", disk: "ディスク", temp: "CPU {n} °C", pods: "Pod {n} 個", empty: "ノードのメトリクスがまだありません。" },
  logs: { title: "ログ", aside: "ログ →", total: "{n} 件", errors: "直近 5 分間、うちエラー {n} 件", topError: "最も多いエラー · {service} · {n} 回", noErrors: "直近 1 時間、エラーはありません。", empty: "最近のログはありません。" },
  incidents: { title: "インシデント", aside: "すべて →", empty: "最近のインシデントはありません。", ongoing: "{d} 継続中", recovered: "{d} 後に回復" },
  changes: { title: "最近の変更", aside: "すべて →", asideCount: "直近 24 時間で {n} 件 · すべて →", empty: "直近 24 時間に変更はありません。" },
};
