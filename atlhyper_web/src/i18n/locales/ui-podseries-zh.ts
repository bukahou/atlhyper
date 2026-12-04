/**
 * Pod 的资源曲线（服务详情的「Pod 资源」两张图）的中文文案。
 */
export const podSeriesZh = {
  cpu: "Pod CPU",
  memory: "Pod 内存",
  sub: "最高的 Pod · 平均 {avg}",
  subStale: "最高的 Pod · 数据停在 {time}",
  limit: "上限 {value}",
  noLimit: "没设上限",
  empty: "最近 1 小时没有 Pod 的资源数据（采集器的 kubelet 统计）。",
  noWorkload: "认不出这个服务的工作负载，没法取 Pod 的资源。",
  cores: "核",
};
