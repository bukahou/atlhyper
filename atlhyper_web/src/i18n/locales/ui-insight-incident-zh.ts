// 事件页第一屏的几句：影响多大、到现在知道的、同一时刻哪台节点断过网（代码见主控 insight 的 codes.go、codes_near.go）
export const incidentCodesZh = {
  "incident.impact_requests": "{count} 个请求失败，占 {pct}%",
  "incident.impact_requests_at": "{name} 有 {count} 个请求失败，占 {pct}%",
  "incident.impact_latency": "P95 最高 {toMs}，之前 {fromMs}",
  "incident.impact_probe": "从外面打开 {host} 失败 {count} 次",
  "incident.known_error_rate": "错误率从 {fromPct}% 升到 {toPct}%，{at} 开始",
  "incident.known_error_rate_at": "错误率到了 {toPct}%，{at} 开始",
  "incident.known_latency": "P95 从 {fromMs} 升到 {toMs}，{at} 开始",
  "incident.known_latency_at": "P95 到了 {toMs}，{at} 开始",
  "incident.known_deploy": "{at} 刚发布过 {name}（{to}）",
  "incident.known_deploy_plain": "{at} 刚发布过 {name}",
  "incident.nic_dropped": "同一时刻 {node} 的网口断过 {count} 次（{at}）",
  "incident.nic_down": "同一时刻 {node} 的网口断开了（{at}），还没连回来",
  "incident.nic_dropped_nodes": "同一时刻有 {count} 台节点的网口断过（{at} 起）",
};
