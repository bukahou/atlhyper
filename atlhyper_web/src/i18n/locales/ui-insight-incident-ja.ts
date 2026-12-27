// インシデント画面の最初に出す文：影響、これまでに分かったこと、同じ時間帯のノードの切断（コードはマスターの insight/codes.go と codes_near.go）
export const incidentCodesJa = {
  "incident.impact_requests": "{count} 件のリクエストが失敗（{pct}%）",
  "incident.impact_requests_at": "{name} で {count} 件のリクエストが失敗（{pct}%）",
  "incident.impact_latency": "P95 は最大 {toMs}、それ以前は {fromMs}",
  "incident.impact_probe": "外部から {host} を開けなかった回数 {count} 回",
  "incident.known_error_rate": "エラー率が {fromPct}% から {toPct}% に上昇（{at} から）",
  "incident.known_error_rate_at": "エラー率が {toPct}% に到達（{at} から）",
  "incident.known_latency": "P95 が {fromMs} から {toMs} に上昇（{at} から）",
  "incident.known_latency_at": "P95 が {toMs} に到達（{at} から）",
  "incident.known_deploy": "{at} に {name} をリリースしたばかり（{to}）",
  "incident.known_deploy_plain": "{at} に {name} をリリースしたばかり",
  "incident.nic_dropped": "同じ時間帯に {node} のネットワークポートが {count} 回切断（{at}）",
  "incident.nic_down": "同じ時間帯に {node} のネットワークポートが切断（{at}）、まだ復旧していません",
  "incident.nic_dropped_nodes": "同じ時間帯に {count} 台のノードでネットワークポートが切断（{at} から）",
};
