/**
 * 計画内の中断の日本語文言。形は ui-expected-zh.ts と同じ。
 */
import type { expectedZh } from "./ui-expected-zh";

export const expectedJa: typeof expectedZh = {
  tag: "計画内",
  cause: { rollout: "{label} のリリース", window: "メンテナンス時間帯「{label}」" },
  causeUnnamed: { rollout: "リリース", window: "メンテナンス時間帯" },
  list: {
    title: "計画内の中断",
    count: "計画内の中断 {n} 件",
    latest: "直近：{cause}、{at} から {d} 途切れました（{state}）",
    latestLive: "途切れています：{cause}、{at} 開始",
    latestUnknown: "直近：{cause}、{at} 開始（{state}）",
    clearing: "すでに低下し、確認中",
    hint: "前もって途切れると分かっているもので、障害ではありません：通知も自動調査もせず、上の件数にも含めません",
    open: "計画内だけを見る",
    back: "すべてのイベントに戻る",
    sorted: "直近に問題が起きた順",
    empty: "計画内の中断はありません",
  },
  notCounted: "計画内の {n} 件は含みません",
  notice: {
    active: {
      rollout: "計画内の中断：{cause}中です。旧バージョンを止めてから新バージョンを起動するリリースのため、途中で必ず途切れます。",
      window: "計画内の中断：いまは{cause}で、この間に起きる問題は想定内です。",
    },
    activeRule: "通知も自動調査もしません。{until} までに回復しなければ通常の障害に切り替え、いつもどおり通知・調査します。",
    past: {
      rollout: "計画内の中断：{cause}では旧バージョンを止めてから新バージョンを起動するため、途中で必ず途切れます。{now}",
      window: "計画内の中断：{cause}の間に起きました。{now}",
    },
    clearing: "すでに低下し、確認中です。",
    clearingRule: "通知も自動調査もしません。回復を確認したらクローズします。確認の前にもう一度途切れ、それが計画に含まれない場合は、通常の障害に切り替えます。",
    recovered: "すでに回復しました。",
    lost: "対象と連絡が取れずクローズしたため、回復したかは不明です。",
    endedRule: "通知も自動調査もしておらず、障害の統計にも含めません。",
    overdue: "もとは計画内の中断として扱っていました（{cause}）。{at} に通常の障害へ切り替え：{why}。",
    overdueNoReason: "もとは計画内の中断として扱っていました（{cause}）。{at} に通常の障害へ切り替えました。",
    overdueRule: "その時点からいつもどおり通知・調査し、障害の統計にも含めます。番号・開始時刻・タイムラインはそのままです。",
  },
  overdueReason: {
    rollout_failed: "リリースが失敗",
    still_down: "リリースの完了後も回復していない",
    deadline: "リリースの期限を過ぎても完了していない",
    not_covered: "回復後にもう一度途切れ、その分は計画に含まれない",
    other_signal: "同じ対象で別の問題も発生",
    cannot_tell: "期限になったがデータを読めず、回復したか確認できない",
    window_ended: "メンテナンス時間帯の終了時点で回復していない",
  },
  timeline: {
    overdue: "計画内の中断を通常の障害に切り替え（{cause}）：{why}",
    overdueNoReason: "計画内の中断を通常の障害に切り替え（{cause}）",
    recovered: "回復を確認",
    closed: "クローズ（計画内の中断は回復を確認したらクローズし、別途の観察はしません）",
  },
  postmortemNotReady: "計画内の中断のためポストモーテムは不要です。回復後に起草することはできます。",
};
