/**
 * Pod 的资源曲线（服务详情的「Pod 资源」两张图、资源抽屉里单个 Pod 的两张图）的中文文案。
 */
export const podSeriesZh = {
  cpu: "Pod CPU",
  memory: "Pod 内存",
  sub: "最高的 Pod · 平均 {avg}",
  subStale: "最高的 Pod · 数据停在 {time}",
  limit: "上限 {value}",
  noLimit: "没设上限",
  empty: "这段时间没有 Pod 的资源数据（采集器的 kubelet 统计）。",
  noWorkload: "认不出这个服务的工作负载，没法取 Pod 的资源。",
  cores: "{n} 核",
  /** 资源抽屉里单个 Pod */
  drawerTitle: "资源曲线",
  podStale: "数据停在 {time}",
  limitShare: "占上限 {pct}%",
  podEmpty: "这段时间没有这个 Pod 的资源数据（采集器的 kubelet 统计）。",
};
