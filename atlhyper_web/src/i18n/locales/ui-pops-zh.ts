/**
 * 顶栏弹出的几个浮层（集群、数据有多新、时间范围、通知、账号）的中文文案。日文在 ui-pops-ja.ts。
 */
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

export const popsZh = {
  clusterTitle: "切换集群",
  clusterOnline: "在线 · {nodes} 个节点",
  clusterOffline: "离线 · 最后上报 {time}",
  clusterCurrent: "现在在看",
  clusterNone: "还没有集群在上报。",
  clusterManage: "管理集群 →",
  freshTitle: "数据有多新",
  signals: { metrics: "指标", traces: "链路", logs: "日志", slo: "SLO", k8s: "K8s 资源" },
  freshNever: "还没有数据",
  notInstalled: "没有装",
  clockAhead: "数据时刻比现在还晚（来源时钟不一致）",
  quiet: "没有新数据（没有请求）",
  freshFailed: "暂时取不到最新的状态，下面各项的更新情况未知。",
  logsSilent: "可能断了（比平时最长的空档还久没来）",
  silentServices: "这几个服务的日志可能断了：{list}",
  silentServiceItem: "{service}（{ago}，平时最长空档 {gap}）",
  silentServiceSep: "、",
  collector: "指标采集",
  collectorUp: "在更新",
  collectorDown: "停了",
  collectorUnknown: "未知",
  signalUnknown: "更新情况未知",
  freshHint: "拉取的（指标、K8s 资源）停了就是断了；靠请求触发的（链路、日志、SLO）安静时只算没流量。断了的会变黄，页面上用到它的块会标「数据旧了」。",
  rangeTitle: "自定义时间",
  rangeFrom: "从",
  rangeTo: "到",
  rangeYesterday: "昨天同一时段",
  rangeLastWeek: "上周同一时段",
  // 时间范围的开始早于最早的数据：按后端给的原因说（过了保留期 / 那时还没开始收）
  rangeBeforeEarliest: {
    expired: "数据最早只留到 {time}，再往前的已过保留期：这段时间前面一截会是空的。",
    started: "从 {time} 开始收数据，再往前没有：这段时间前面一截会是空的。",
  } satisfies Record<Exclude<Schemas["FreshnessResponse"]["earliestReason"], "">, string> as Record<string, string>,
  rangeApply: "应用",
  rangeApplied: "时间范围已更新，所有页面一起变",
  bellTitle: "最近的通知",
  bellItem: "{time} · 已发给 {receiver}",
  bellOpen: "查看事件",
  bellEmpty: "最近没有发出通知。",
  bellSettings: "通知设置 →",
  language: "语言",
  theme: "外观",
  dark: "深色",
  light: "浅色",
  members: "成员与权限 →",
  logout: "退出登录",
  loggedOut: "已退出登录",
  logoutFailed: "这次没能退出登录（登录仍有效），请稍后再试。",
  loginLink: "登录 →",
};
