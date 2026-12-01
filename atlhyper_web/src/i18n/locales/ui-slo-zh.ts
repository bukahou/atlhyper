/**
 * SLO 页的中文文案。日文在 ui-slo-ja.ts。
 */
export const sloZh = {
  crumb: "SLO",
  title: "SLO",
  desc: "每个对外入口答应用户的服务质量，和现在做到了多少。",
  window: "统计窗口：{window}",
  windows: { "1h": "最近 1 小时", "6h": "最近 6 小时", "24h": "最近 24 小时", "3d": "最近 3 天", "7d": "最近 7 天" } as Record<string, string>,
  stats: {
    passing: "达标",
    passingNote: "{total} 个入口",
    avg: "平均可用性",
    tightest: "预算最紧",
    slowest: "最慢的入口",
    p95Of: "{host} 的 P95",
    none: "—",
  },
  table: {
    title: "对外入口",
    hint: "{count} 个 · 点一行看下面的详情",
    entry: "入口",
    bars: "最近 7 天",
    bars24h: "最近 24 小时",
    availability: "可用性",
    p95: "P95",
    budget: "错误预算还剩",
    empty: "还没有对外入口的数据。",
  },
  status: { healthy: "达标", warning: "没达标", critical: "没达标", unknown: "没有数据" } as Record<string, string>,
  barsAria: "{host} 最近 7 天每 6 小时一格的状态",
  detail: {
    through: "经过 {services}",
    budget: "错误预算",
    budgetSub: "这个窗口里还能出多少错，掉到 0 就是没守住承诺",
    latency: "延迟分布",
    latencySub: "每根柱子是一个耗时区间的请求数",
    codes: "响应结果",
    codesSub: "这个窗口里的请求",
    code: { "2xx": "2xx 成功", "3xx": "3xx 跳转", "4xx": "4xx 请求有误", "5xx": "5xx 服务出错" } as Record<string, string>,
    empty: "这个窗口里没有数据。",
    le: "{ms} 以内",
  },
};
