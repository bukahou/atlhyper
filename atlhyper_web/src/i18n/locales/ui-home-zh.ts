/**
 * 总览（新界面首页）的中文文案。日文在 ui-home-ja.ts。简报的句子模板在 ui-insight-*（与每页那句共用）。
 */
export const homeZh = {
  crumb: "总览",
  aitag: "AtlHyper 简报",
  anomaliesMore: "另外 {n} 个",
  generated: "{time} 生成",
  dayZone: "「最近 7 天」按 {tz} 时区切天",
  basisLead: "依据",
  basis: { traces: "链路", metrics: "指标", logs: "日志", k8s_events: "K8s 事件" } as Record<string, string>,
  pill: { clearing: "已回落，确认中", incident: "事件进行中 · 已持续 {d}", incidentNoSince: "事件进行中", calm: "一切正常 · 已连续 {d} 没有事件", calmNoSince: "一切正常", learning: "刚开始看", watch: "需要留意 · 已连续 {d} 没有事件", watchNoSince: "需要留意", unknown: "读不到事件汇总", unknownNoSince: "读不到事件汇总" },
  partial: "这份简报有几项没读到：{parts}。",
  parts: { signals: "全站请求与延迟", incidents: "事件汇总", risk: "风险分", incident_detail: "事件详情", investigation: "调查结论", slo: "入口达标情况" } as Record<string, string>,
  actions: { viewIncident: "查看事件", incidents: "看事件回顾", ask: "继续调查", askCalm: "问点什么" },
  askPlaceholder: "问 AtlHyper，比如「checkout 为什么变慢了」，回车提问",
  askLocked: "提问要{need}",
  chain: { title: "故障是怎么传过来的", sub: "红点是每一环开始出问题的时刻", fromRoot: "从源头传到最后一环" },
  p95: { title: "全站 · P95 延迟", sub: "{window}，各入口的延迟分布相加后取 P95", empty: "{window}没有入口的延迟数据。", filling: "刚启动，曲线还在攒，过几分钟就有。" },
  // 各块的时间窗（长度由后端随数据给，这里只是写法）
  win: { last: "最近 {span}", now: "现在的读数", m: "{n} 分钟", h: "{n} 小时", d: "{n} 天", hm: "{h} 小时 {m} 分钟" },
  kpiWindow: "数是{value} · 曲线{window}",
  loadFailed: "简报没取到",
  unavailable: "还生成不了简报：这个集群还没有数据。",
  kpi: { rps: "入口请求量", error_rate: "入口错误率", p95: "入口 P95 延迟", risk: "风险分" } as Record<string, string>,
  units: { percent: "%", score: "/ 100" } as Record<string, string>,
  services: { title: "服务", aside: "{n} 个 · 全部 →", asidePlain: "全部 →", asideTop: "前 {shown} 个，共 {n} 个 · 全部 →", empty: "{window}没有服务的链路数据。" },
  ingress: { title: "对外入口", aside: "{n} 个 · SLO →", asidePlain: "SLO →", empty: "还没有入口的 SLO 数据。", rest: "另外 {n} 个", quiet: "{n} 个在目标窗口里没有请求", sep: "，", window: "达标按目标窗口（{target}）· 色带{bars}" },
  nodes: { title: "节点", aside: "{n} 个 · 基础设施 →", asideTop: "前 {shown} 个，共 {n} 个 · 基础设施 →", asidePlain: "基础设施 →", cpu: "CPU", mem: "内存", disk: "磁盘", temp: "CPU {n} °C", pods: "{n} 个 Pod", empty: "还没有节点指标。" },
  logs: { title: "日志", aside: "日志 →", total: "{window} {n} 条", errors: "其中错误 {n} 条", chart: "柱图{window}", topError: "{window}出现最多的错误 · {service} · {n} 次", noErrors: "{window}没有错误。", totalFailed: "条数没取到", topErrorFailed: "出现最多的错误没取到", empty: "最近没有日志。" },
  incidents: { title: "事件", aside: "全部 →", empty: "最近没有事件。", ongoing: "已持续 {d}", recovered: "持续 {d} 后恢复", window: "不限时间，最近出过问题的 {n} 起" },
  changes: { title: "最近的变更", aside: "全部 →", asideCount: "{window} {n} 条 · 全部 →", empty: "{window}没有变更。", emptySince: "没有变更的记录。{at} 才开始看这个集群，再往前有没有变更不知道。" },
};
