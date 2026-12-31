/**
 * 90 天、1 年的历史（节点、机器、服务）的中文文案。日文在 ui-history-ja.ts，英文在 ui-history-en.ts。
 */
export const historyZh = {
  /** 图上面的一句：一个点是多长、线与带各是什么 */
  machine: { day: "一个点是一天：线是平均，淡的一条带是那天的最低到最高。", hour: "一个点是一小时：线是平均，淡的一条带是那一小时的最低到最高。" },
  service: { day: "一个点是一天：请求的淡带是那天最少到最多的一小时，耗时的淡带顶上是那天最慢的一小时。", hour: "一个点是一小时。" },
  since: "从 {time} 起才有数，再往前没有存。",
  near: "还不够所选的那么长，图先画最近 {span}。",
  none: "这段时间没有存下的数。",
  /** 指着的那一格 */
  cell: "{from} 起的 {span}",
  partial: "只有 {n} 小时有数",
  latest: { day: "最近一天的平均", hour: "最近一小时的平均" },
  average: "平均",
  lowHigh: "最低 {lo}，最高 {hi}",
  between: "{lo} – {hi}",
  titles: { disk: "磁盘读写 · {device}", mount: "磁盘空间 · {mount}", load: "负载", requests: "每小时的请求" },
  size: "共 {size}",
  requests: "共 {n} 次",
  overall: "整段时间",
  perHour: "平均每小时 {n} 次",
  fewestMost: "最少的一小时 {fewest}，最多 {most}",
  slowest: "最慢的一小时 {time}：{ms}",
  noRequests: "这段时间没有请求。",
  /** 只留 7 天的几块旁边写的 */
  weekOnly: {
    programs: "谁在用只留 7 天：这里是最近 7 天",
    programsGone: "只留 7 天，这一段已经没有了。",
    overview: "接口与调用只留 7 天：下面几块看的是最近 7 天。",
    operations: "接口与调用只留 7 天：这里看的是最近 7 天。",
    runtime: "运行时只留 7 天：这里看的是最近 7 天。",
    from: "接口与调用只留 7 天：从 {time} 起才有数。",
  },
};
