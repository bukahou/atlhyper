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
  /** CPU 图下面：这段时间里被限流的情况，每个被限的容器一行 */
  throttleHigh: "容器 {name} 经常被限流：{pct}% 的时间段里用完了 CPU 上限、停下来等。",
  throttleSome: "容器 {name} 偶尔被限流：{pct}% 的时间段里用完了 CPU 上限、停下来等。",
  /** 接在上面两句后面，只在工作负载（多个 Pod）时写 */
  throttleWorst: "最多的 Pod 是 {pod}，{pct}%。",
  throttleNone: "没有被限流。",
  throttleNoLimit: "没有设 CPU 上限，不会被限流。",
  throttleNoData: "没有采到有没有被限流。",
  /** 别的容器有数，这几个设了上限却没有 */
  throttleMissing: "容器 {names} 没有采到有没有被限流。",
  throttleFailed: "有没有被限流这一次没查到。",
};
