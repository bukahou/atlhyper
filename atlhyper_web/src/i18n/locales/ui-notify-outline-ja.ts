/** 通知設定「いま何を通知するか」の日本語文言 */
import type { notifyOutlineZh } from "./ui-notify-outline-zh";

export const notifyOutlineJa: typeof notifyOutlineZh = {
  say: {
    ok: "問題が起きたら {names} に通知します",
    partly: "問題が起きたら {names} に通知します。ただし問題のある送信先があります",
    none: "いまは問題が起きても誰にも届きません",
    off: "インシデントの通知がオフです。問題が起きても送りません",
  },
  fix: { none: "送信先を見る", off: "オンにする" },
  quiet: "有効中：{list}。対象は通知しません。",
  quietSilences: "サイレンス {n} 件",
  quietWindows: "メンテナンス {n} 件",
  title: "何を誰に送るか",
  what: "何が起きたら",
  to: "送信先",
  why: "決めているもの",
  topics: { incident: "問題が起きた（インシデント）", heartbeat: "Station が応答しない", telemetry: "監視データが途切れた", k8s_event: "K8s イベント 1 件ごと" },
  everySeverity: "すべての重大度",
  severities: "重大度 {list}",
  otherClusters: "その他のクラスタ",
  off: "オフ、送りません",
  outcome: { muted: "誰にも送らないルール", below_min: "ポリシーの最低重大度に届かず、送りません", nobody: "送るはずが、送信先がありません", cannot: "誰にも届きません" },
  problem: { disabled: "無効", no_webhook: "Webhook 未設定", no_recipients: "宛先未設定", no_smtp: "メール送信が未設定", unsupported: "不明な種類", last_failed: "前回は送れませんでした" },
  byRule: "ルール「{name}」",
  byPolicy: "ルールに当たらないものはポリシー",
  last: "最後の送信：{when} → {name}、{status}",
  never: "まだ通知を送っていません",
  allSent: "送信履歴を見る",
};
