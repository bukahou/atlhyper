/**
 * 服务（列表、依赖图、服务详情）的中文文案。日文在 ui-services-ja.ts。
 */
export const servicesZh = {
  crumb: "服务",
  title: "服务",
  desc: "{count} 个服务。请求量、错误率和延迟来自链路数据。",
  all: "全部",
  list: "列表",
  map: "依赖图",
  tableTitle: "全部服务",
  sortHint: "按影响排序",
  empty: "这个集群还没有链路数据。",
  noMatch: "这个命名空间里没有服务。",
  cols: { service: "服务", namespace: "命名空间", rps: "请求量", error: "错误率", p50: "P50", p95: "P95", p99: "P99", pods: "Pod" },
  status: { slow: "变慢", affected: "受波及", ok: "正常", unknown: "未知" } as Record<string, string>,
  units: { perSec: "{n}/秒", ms: "{n} 毫秒", s: "{n} 秒" },
};
