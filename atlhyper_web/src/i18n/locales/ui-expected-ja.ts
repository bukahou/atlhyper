/**
 * 計画内の中断の日本語文言。形は ui-expected-zh.ts と同じ。
 */
import type { expectedZh } from "./ui-expected-zh";

export const expectedJa: typeof expectedZh = {
  tag: "計画内",
  cause: { rollout: "{label} のリリース", window: "メンテナンス時間帯「{label}」", cordon: "ノード {label} のメンテナンス" },
  causeUnnamed: { rollout: "リリース", window: "メンテナンス時間帯", cordon: "ノードのメンテナンス" },
  list: {
    title: "計画内の中断",
    count: "計画内の中断 {n} 件",
    round: {
      liveOne: "途切れています：{cause}、{at} 開始",
      live: "途切れています：{cause}、{at} 開始、合わせて {total} 件",
      pastOne: "直近：{cause}、{at} から {d}途切れました",
      past: "直近：{cause}、{at} 開始、合わせて {total} 件、それぞれ {d}途切れました",
      pastOneUnknown: "直近：{cause}、{at} 開始",
      pastUnknown: "直近：{cause}、{at} 開始、合わせて {total} 件",
      span: "{a}〜{b}",
      joiner: "、",
      states: { ongoing: "{n} 件はまだ途切れています", recovered: "{n} 件は回復済み", clearing: "{n} 件はすでに低下し確認中", lost: "{n} 件は連絡が取れずクローズ（回復したかは不明）", overdue: "{n} 件は通常の障害に切り替え" },
      stateOne: { recovered: "回復済み", clearing: "すでに低下し、確認中", lost: "連絡が取れずクローズ（回復したかは不明）", overdue: "通常の障害に切り替え" },
      stateAll: { recovered: "すべて回復済み", clearing: "すべて低下し、確認中", lost: "すべて連絡が取れずクローズ（回復したかは不明）", overdue: "すべて通常の障害に切り替え" },
    },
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
      cordon: "計画内の中断：{cause}中です。先に新しい Pod の受け付けを止めてから停止したノードなので、障害として扱いません。",
    },
    activeRule: "通知も自動調査もしません。{until} までに回復しなければ通常の障害に切り替え、いつもどおり通知・調査します。",
    past: {
      rollout: "計画内の中断：{cause}では旧バージョンを止めてから新バージョンを起動するため、途中で必ず途切れます。{now}",
      window: "計画内の中断：{cause}の間に起きました。{now}",
      cordon: "計画内の中断：{cause}で、先に新しい Pod の受け付けを止めてから停止しました。{now}",
    },
    clearing: "すでに低下し、確認中です。",
    clearingRule: "通知も自動調査もしません。回復を確認したらクローズします。確認の前にもう一度途切れ、それが計画に含まれない場合は、通常の障害に切り替えます。",
    clearingWindowRule: "通知も自動調査もしません。回復を確認したら、時間帯の終了（{until}）でクローズします。",
    recovered: "すでに回復しました。",
    lost: "対象と連絡が取れずクローズしたため、回復したかは不明です。",
    endedRule: "通知も自動調査もしておらず、障害の統計にも含めません。",
    overdue: "もとは計画内の中断として扱っていました（{cause}）。{at} に通常の障害へ切り替え：{why}。",
    overdueNoReason: "もとは計画内の中断として扱っていました（{cause}）。{at} に通常の障害へ切り替えました。",
    overdueRule: "その時点からいつもどおり通知・調査し、障害の統計にも含めます。番号・開始時刻・タイムラインはそのままです。",
  },
  viewWindow: "この時間帯を見る",
  overdueReason: {
    rollout_failed: "リリースが失敗",
    still_down: "リリースの完了後も回復していない",
    deadline: "リリースの期限を過ぎても完了していない",
    not_covered: "回復後にもう一度途切れ、その分は計画に含まれない",
    other_signal: "同じ対象で別の問題も発生",
    cannot_tell: "期限になったがデータを読めず、回復したか確認できない",
    window_ended: "メンテナンス時間帯の終了時点で回復していない",
    node_not_back: "ノードが停止してから 15 分たっても戻っていない",
  },
  timeline: {
    overdue: "計画内の中断を通常の障害に切り替え（{cause}）：{why}",
    overdueNoReason: "計画内の中断を通常の障害に切り替え（{cause}）",
    recovered: "回復を確認",
    closed: "クローズ（計画内の中断は別途の観察をしません：回復を確認したらクローズし、メンテナンス時間帯のものは時間帯の終了でクローズします）",
  },
  postmortemNotReady: "計画内の中断のためポストモーテムは不要です。回復後に起草することはできます。",
};
