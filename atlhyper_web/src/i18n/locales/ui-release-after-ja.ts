import type { releaseAfterZh, releaseCodesZh } from "./ui-release-after-zh";

/** リリース後に悪化したかどうか（概要・変更・サービス一覧で共通） */
export const releaseAfterJa: typeof releaseAfterZh = {
  services: "サービス {n} 個",
  some: "{n} 個は{text}",
  named: "{names} が{text}",
  namedMore: "{names} など {n} 個が{text}",
  justNow: "リリース直後、様子見中",
  plain: {
    watching: "リリースから {n} 分、様子見中",
    fine_so_far: "最初の {n} 分は悪化なし",
    fine: "その後の悪化なし",
    replaced: "{n} 分後に次のリリースがあり、判断できず",
    few_samples: "リクエストが少なく判断できず",
    no_requests: "その後リクエストなし",
    no_baseline: "普段の値がまだ分からず比較できず",
    unread: "その後の様子は取得できず",
  },
  worse: {
    still_worse: { errors: "エラー増加", slower: "遅延" },
    recovered: { errors: "一時エラー増加、回復済み", slower: "一時遅延、回復済み" },
    unclear: { errors: "一時エラー増加、今はリクエストが少なく回復したか不明", slower: "一時遅延、今はリクエストが少なく回復したか不明" },
    replaced_worse: { errors: "一時エラー増加、その後に次のリリースあり", slower: "一時遅延、その後に次のリリースあり" },
  },
  row: {
    lead: "{at} のリリース後に{what}",
    slower: "遅延：{metric} {before} → {after}",
    slowerUsual: "遅延：{metric} {after}（普段は最大 {usual}）",
    errors: "エラー増加：エラー率 {before} → {after}",
    errorsUsual: "エラー増加：エラー率 {after}（普段は最大 {usual}）",
  },
};

export const releaseCodesJa: typeof releaseCodesZh = {
  "service.release_slower": "{at} のリリース後に遅くなりました。{metric} が {beforeMs} から {afterMs} になっています（リリース前 {minutes} 分との比較）。",
  "service.release_slower_usual": "{at} のリリース後に遅くなりました。P99 が {afterMs} になっています（普段は最大 {usualMs}）。",
  "service.release_errors": "{at} のリリース後にエラーが増えました。エラー率が {afterPct}% になっています（普段は最大 {usualPct}%）。",
  "service.release_recovered": "{at} のリリース後に悪化しましたが、すでに回復しています。",
  "service.release_unclear": "{at} のリリース後に悪化しました。今はリクエストが少なく、回復したかどうか判断できません。",
  "service.release_watching": "{at} にリリースしたばかりです（{minutes} 分経過）。悪化していないか確認中です。",
  "service.release_unread": "直近のリリース後に悪化したかどうかは取得できませんでした。",
  "map.release_worse": "{count} 個のサービスがリリース後に悪化したままです。まず {first} を確認してください。",
};
