/**
 * 「出了什么事」：标题、列表、总览共用。每一段与通知里的字相同（后端 wording 的 NowCopy），由 lib/incident/what.test.ts 按同一份样例核对。
 * {who} 是谁，{clause} 是下面拼好的一段，{v} 是带单位的数。日文在 ui-what-ja.ts，英文在 ui-what-en.ts。
 */
export const whatZh = {
  title: {
    failing: "{who} 有 {clause}",
    failingLive: "{who} 有 {v} 的请求在失败",
    slow: "{who} 变慢：{clause}",
    few_requests: "{who} 的请求少了：{clause}",
    requests_off: "{who} 的请求量和平时不一样：{clause}",
    error_logs: "{who} 的错误日志多了：{clause}",
    rollout: "{who} 发布卡住：{clause}",
    cert_expiring: "{who} 的证书{clause}",
    plain: "{who} {clause}",
    /** 什么都没记下的旧事件 */
    unknown: "{who} 出了问题",
  } as Record<string, string>,
  wholeCluster: "全集群",
  sep: "，",
  level: { ms: "P95 {v}", percent: "{v} 的请求失败", per_minute: "每分钟请求数 {v}", per_5m: "5 分钟的错误日志 {v}", p99_ms: "P99 {v}", avg_ms: "平均耗时 {v}", per_second: "每秒请求数 {v}" } as Record<string, string>,
  amount: { ms: "{v} 毫秒", percent: "{v}%", per_minute: "{v} 个", per_5m: "{v} 条", p99_ms: "{v} 毫秒", avg_ms: "{v} 毫秒", per_second: "{v} 个" } as Record<string, string>,
  seconds: "{v} 秒",
  usual: { about: "平时 {v}", most: "平时最多 {v}", least: "平时至少 {v}", accepted: "认作新的平时的是 {v}" } as Record<string, string>,
  usualPerMinute: "平时每分钟至少 {v}",
  noRequests: "一个请求都没有",
  operation: "主要是接口 {name}：现在 {now}，平时 {usual}",
  operationNew: "主要是接口 {name}：现在 {now}，以前没见过这个接口",
  services: "主要来自 {list}",
  container: "容器{reason}",
  restarted: "容器重启了",
  node: { not_ready: "连不上了（不就绪）", rebooted: "重启了" } as Record<string, string>,
  event: {
    Failed: "容器起不来", FailedScheduling: "Pod 排不上节点", FailedMount: "存储卷挂不上", FailedAttachVolume: "存储卷挂不上", OOMKilled: "容器内存超限被终止",
    BackOff: "容器起来就退出，反复重启", CrashLoopBackOff: "容器起来就退出，反复重启", Unhealthy: "健康检查不过", NodeNotReady: "所在的节点不就绪",
  } as Record<string, string>,
  down: { none: "{n} 个副本全断了", noneOne: "唯一的副本断了", some: "{n} 个副本断了 {down} 个" },
  noPods: "要 {n} 个副本，一个 Pod 都没有",
  memoryKilled: "内存到了上限 {limit}",
  memoryKilledNoLimit: "节点的内存不够，容器 {container}（没设上限）",
  memoryKilledMany: "反复被系统终止",
  memoryFilling: "内存快到上限（现在 {now}，上限 {limit}）",
  unreachable: "从外面打不开",
  behind: "背后的 {name} 一个就绪的都没有",
  cert: "还剩 {n} 天",
  condition: "「{name}」过线：现在 {v}",
  conditionHidden: "过了一条自定的告警线",
  conditionLine: { gt: "高于 {v}", lt: "低于 {v}" } as Record<string, string>,
  noOwnSignal: "它自己没有异常，是它依赖的对象出了问题",
  /** 合成一行的几起 */
  group: {
    simultaneous: "{n} 个网址从外面打不开",
    simultaneousOther: "{title}，一共 {n} 个对象这样",
    release: "一次发布有 {n} 个对象出了问题：{clause}",
    replicas: "{title}，{n} 起先后都这样",
    node: "{title}，连同它一共 {n} 个对象出了问题",
  } as Record<string, string>,
  dragged: "牵连 {names}",
  draggedMore: "牵连 {names} 等 {n} 个",
  kinds: {
    failing: "请求失败", slow: "变慢", no_requests: "没有请求", few_requests: "请求少了", requests_off: "请求量不对", error_logs: "错误日志多了", container: "容器出问题", restarted: "容器重启",
    event: "K8s 报的问题", node: "节点出问题", unavailable: "副本断了", no_pods: "没有 Pod", memory_killed: "内存到上限", memory_filling: "内存快满", unreachable: "从外面打不开", cert_expiring: "证书快到期", condition: "告警条件过线", release: "发布时出的",
  } as Record<string, string>,
};
