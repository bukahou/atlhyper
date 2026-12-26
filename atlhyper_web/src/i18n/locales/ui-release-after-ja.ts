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
    already_worse: { errors: "リリース前からエラー増加、その後の悪化なし", slower: "リリース前から遅延、その後の悪化なし" },
    already_recovered: { errors: "リリース前からエラー増加、その後回復", slower: "リリース前から遅延、その後回復" },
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
  "watch.release_slower": "{at} のリリース後に遅くなりました。{metric} が {beforeMs} から {afterMs} に。アラートを出すほどではありません",
  "watch.release_slower_usual": "{at} のリリース後に遅くなりました。P99 が {afterMs} に（普段は最大 {usualMs}）。アラートを出すほどではありません",
  "watch.release_errors": "{at} のリリース後にエラーが増えました。エラー率が {afterPct}% に（普段は最大 {usualPct}%）。アラートを出すほどではありません",
  "brief.scope_but": "サービス {services} 件、公開ドメイン {hosts} 件、ノード {nodes} 台は、次の点を除いて普段どおりです。",
  "brief.release_slower": "{name} がリリース後に遅くなりました（下を参照）。",
  "brief.release_errors": "{name} でリリース後にエラーが増えました（下を参照）。",
  "brief.release_worse": "{name} など {count} 件のサービスがリリース後に悪化しました（下を参照）。",
  "brief.unsure": "サービス {count} 件は普段の値を学習中で、まだ判断できません。",
  "services.ok_some": "{ok} 個のサービスは正常です。",
  "services.unsure": "{count} 個は普段の値を学習中で、まだ判断できません。",
  "service.release_slower": "{at} のリリース後に遅くなりました。{metric} が {beforeMs} から {afterMs} になっています（リリース前 {minutes} 分との比較）。",
  "service.release_slower_usual": "{at} のリリース後に遅くなりました。P99 が {afterMs} になっています（普段は最大 {usualMs}）。",
  "service.release_errors": "{at} のリリース後にエラーが増えました。エラー率が {afterPct}% になっています（普段は最大 {usualPct}%）。",
  "service.release_recovered": "{at} のリリース後に悪化しましたが、すでに回復しています。",
  "service.release_unclear": "{at} のリリース後に悪化しました。今はリクエストが少なく、回復したかどうか判断できません。",
  "service.release_watching": "{at} にリリースしたばかりです（{minutes} 分経過）。悪化していないか確認中です。",
  "service.release_already": "{at} のリリース前から悪化していて、その後さらに悪くはなっていません。このリリースが原因ではありません。",
  "service.release_fixed": "{at} のリリース前から悪化していましたが、リリース後に回復しました。",
  "service.release_unread": "直近のリリース後に悪化したかどうかは取得できませんでした。",
  "map.release_worse": "{count} 個のサービスがリリース後に悪化したままです。まず {first} を確認してください。",
};
