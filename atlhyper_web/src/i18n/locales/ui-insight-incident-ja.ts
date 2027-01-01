// インシデント画面の最初に出す文：影響、これまでに分かったこと、同じ時間帯のノードの切断（コードはマスターの phrases/codes.go と codes_near.go）
export const incidentCodesJa = {
  "incident.impact_requests": "{count} 件のリクエストが失敗（{pct}%）",
  "incident.impact_requests_at": "{name} で {count} 件のリクエストが失敗（{pct}%）",
  "incident.impact_latency": "P95 は最大 {toMs}、それ以前は {fromMs}",
  "incident.impact_probe": "外部から {host} を開けなかった回数 {count} 回",
  "incident.nic_dropped": "同じ時間帯に {node} のネットワークポートが {count} 回切断（{at}）",
  "incident.nic_down": "同じ時間帯に {node} のネットワークポートが切断（{at}）、まだ復旧していません",
  "incident.nic_dropped_nodes": "同じ時間帯に {count} 台のノードでネットワークポートが切断（{at} から）",
};
