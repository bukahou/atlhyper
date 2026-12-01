/**
 * 事件（列表与一起事件）的中文文案。日文在 ui-incidents-ja.ts。
 */
export const incidentsZh = {
  crumb: "事件",
  title: "事件",
  desc: "系统发现的异常，同一个主体的合并成一起。每起事件一页讲清楚。",
  filters: { all: "全部", active: "进行中", recovered: "已恢复" },
  stats: {
    active: "进行中",
    activeNone: "没有",
    last7d: "最近 7 天",
    severe: "严重 {n} 起",
    mttr: "平均恢复时间",
    mttrPrev: "上一周 {m} 分钟",
    mttrNone: "最近 7 天没有恢复的事件",
    top: "最常出事",
    topNote: "30 天内 {n} 次",
    unit: "起",
    minutes: "分钟",
    none: "—",
  },
  daily: { title: "最近 7 天", sub: "每天的事件数", warning: "警告", critical: "严重", empty: "最近 7 天没有事件。" },
  recurring: { title: "反复出现的", sub: "30 天内出事最多的主体", times: "30 天内 {n} 次", empty: "30 天内没有反复出事的主体。" },
  table: { title: "全部事件", hint: "按开始时间排序", incident: "事件", severity: "严重度", started: "开始", duration: "持续", risk: "峰值风险", empty: "没有事件。" },
  severity: { critical: "严重", high: "高", medium: "中", low: "低" } as Record<string, string>,
  state: { warning: "进行中", incident: "进行中", recovery: "恢复观察中", stable: "已恢复", healthy: "已恢复" } as Record<string, string>,
  subjectType: { deployment: "Deployment", statefulset: "StatefulSet", daemonset: "DaemonSet", job: "Job", cronjob: "CronJob", pod: "Pod", service: "服务", node: "节点", ingress: "入口" } as Record<string, string>,
  detail: { notFound: "找不到这起事件（可能已经过了保留期）。" },
  duration: { s: "{n} 秒", m: "{n} 分钟", h: "{h} 小时 {m} 分钟", d: "{d} 天 {h} 小时" },
};
