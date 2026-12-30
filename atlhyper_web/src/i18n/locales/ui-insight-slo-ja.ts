// SLO 页与入口的结论（代码见主控 insight 的 codes.go、codes_slo.go）
export const sloCodesJa = {
  "slo.none": "外部向けドメインの SLO データがまだありません。",
  "slo.ok": "{total} 個のドメインがすべて目標を満たしています（{span}で計算）。",
  "slo.too_early": "{count} 個のドメインはデータがまだ少なく（{dataSeconds}のみ）、判断を保留しています。",
  "slo.partial_data": "データはまだ {dataSeconds}しかなく、{span}に足りません。いまある分で計算しています。",
  "slo.no_traffic": "{total} 個のドメインにリクエストがなく（{span}で計算）、達成状況はまだ判断できません。",
  "slo.quiet_domains": "ほかに {count} 個はリクエストがありません。",
  "slo.not_collected": "今回は {count} 個のドメインのデータを読み取れず、達成状況を判断できません。",
  "slo.breaching": "{total} 個のドメインのうち {count} 個が目標を下回っています（{span}で計算）。最も悪いのは {host} です。",
  "slo.outside_down": "{host} が外部から開けません（開けないのは全部で {count} 個）。",
  "slo.exhaust": "今のペースだと、{host} のエラーバジェットは {exhaustSeconds}後に使い切ります。",
  "slo.cert_expiring": "{host} の証明書はあと {daysLeft} 日で期限切れになり、まだ更新の兆候がありません（期限が近いのは全部で {count} 個）。",
};
