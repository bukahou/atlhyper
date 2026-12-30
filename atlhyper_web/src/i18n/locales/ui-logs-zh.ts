/**
 * 日志页的中文文案。日文在 ui-logs-ja.ts。
 */
export const logsZh = {
  crumb: "日志",
  title: "日志",
  search: "搜关键词，回车生效",
  searchLocked: "按关键词搜要{need}",
  ask: "让 AtlHyper 帮我找",
  topErrors: { title: "出现最多的错误", all: "全部 {n} 种", failed: "出现最多的错误没取到" },
  filters: { level: "级别", service: "服务", namespace: "命名空间", chip: "{label}：{value}", searchChip: "“{q}”" },
  chart: { drag: "拖一段，只看那一段", bar: "{at} · {n} 条", barWithErrors: "{at} · {n} 条，其中错误 {errors} 条", title: "每个时段的日志条数", empty: "这个时间范围里没有日志。", oldAgent: "这个集群的 Station 或 v3 的 Agent 版本较旧，没有按级别的汇总。" },
  levelAll: "全部",
  sources: { app: "应用", container: "容器输出" } as Record<string, string>,
  levels: { error: "错误", warn: "警告", info: "信息", other: "其他" } as Record<string, string>,
  compare: "对照 · {service} 的 P95 延迟，同一段时间",
  facets: { services: "服务", namespaces: "命名空间", sources: "来源", none: "没有。" },
  list: {
    title: "日志",
    hint: "最新的在上面 · 点一行展开",
    more: "加载更早的",
    empty: "这个时间范围里没有符合条件的日志。",
    containerHidden: "另有 {n} 条容器日志没有列出：它们的正文要{need}才能看。",
    containerNotSearched: "没有搜容器日志（这段时间有 {n} 条）：它们的正文要{need}才能看。",
    latest: "最新的 {count} 条 · 点一行展开",
    shownUntil: "到 {to} 为止共 {total} 条，这里列出 {count} 条",
    paused: "已暂停自动刷新：展开或往前翻时列表停在 {to} 为止，不会被新日志挤走。",
    resume: "回到最新",
    capped: "最多往前翻到 {max} 条；更早的请缩小时间范围或加筛选。",
  },
  fields: { level: "级别", machine: "外面的机器", service: "服务", namespace: "命名空间", pod: "Pod", container: "容器", time: "时间", timeUtc: "时间（UTC 原文）", scope: "来源", trace: "所在请求", attributes: "字段" },
};
