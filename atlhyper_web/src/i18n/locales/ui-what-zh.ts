/**
 * 「出了什么事」：标题、列表、总览共用。每一段与通知里的字相同（后端 wording 的 NowCopy），由 lib/incident/what.test.ts 按同一份样例核对。
 * {who} 是谁，{clause} 是下面拼好的一段，{v} 是带单位的数。日文在 ui-what-ja.ts，英文在 ui-what-en.ts。
 */
import { hardwareSaidZh } from "./ui-hardware-said-zh";
import { middlewareSaidZh } from "./ui-middleware-said-zh";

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
    machine_silent: "机器 {who} {clause}",
    plain: "{who} {clause}",
    /** 什么都没记下的旧事件 */
    unknown: "{who} 出了问题",
  } as Record<string, string>,
  wholeCluster: "全集群",
  /** 说的是这个对象本身（与通知里的叫法相同） */
  clusterLogs: "全集群的错误日志",
  sep: "，",
  listSep: "、",
  level: { ms: "P95 {v}", percent: "{v} 的请求失败", per_minute: "每分钟请求数 {v}", per_5m: "5 分钟的错误日志 {v}", p99_ms: "P99 {v}", avg_ms: "平均耗时 {v}", per_second: "每秒请求数 {v}" } as Record<string, string>,
  amount: { ms: "{v} 毫秒", percent: "{v}%", per_minute: "{v} 个", per_5m: "{v} 条", p99_ms: "{v} 毫秒", avg_ms: "{v} 毫秒", per_second: "{v} 个" } as Record<string, string>,
  seconds: "{v} 秒",
  usual: { about: "平时 {v}", most: "平时最多 {v}", least: "平时至少 {v}", accepted: "认作新的平时的是 {v}" } as Record<string, string>,
  usualTimes: "是平时的 {n} 倍（平时 {v}）",
  usualPerMinute: "平时每分钟至少 {v}",
  noRequests: "一个请求都没有",
  operation: "主要是接口 {name}：现在 {now}，平时 {usual}",
  operationNew: "主要是接口 {name}：现在 {now}，以前没见过这个接口",
  operationSeldom: "主要是接口 {name}：现在 {now}，平时很少用，之前只来过 {times} 次",
  onlyOperation: "接口 {name}（占请求的 {share}%）的 {what}",
  wholeServiceFine: "整个服务的 P95 看不出变慢",
  services: "主要来自 {list}",
  container: "容器{reason}",
  restarted: "容器重启了",
  newVersion: "新版本起不来，旧版本还在接请求",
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
  certExpired: "证书过期了",
  behind: "背后的 {name} 一个就绪的都没有",
  cert: "还剩 {n} 天",
  /** 不在 K8s 里的机器没有声音了：标题里的一句，与后面接的几段（与通知同样的几段，不写多久） */
  machine: {
    silent: "没有声音了", some: "{who} 等 {n} 台机器同时没有声音了", all: "外面的机器都没有声音了",
    why: "可能关机了、断网了，或监控程序停了，从这里分不出来", disk: "磁盘上一次是 {n}%",
    together: "{names} 差不多同时停的", togetherAll: "一共 {n} 台，差不多同时停的", more: "{names} 等 {n} 台",
    sharedCause: "多半是它们那边的网络，或到 AtlHyper 的入口", commonCause: "多半是网络或入口，不是机器自己",
  },
  /** 外面的机器上的脚本失败了、没按时跑（与通知同样的几段，不写什么时候） */
  script: {
    failed: "机器 {machine} 的脚本 {script} 失败了", failedCode: "机器 {machine} 的脚本 {script} 失败了，退出码 {code}", late: "机器 {machine} 的脚本 {script} 没有按时跑",
    took: "用了 {time}", tookUsual: "用了 {time}，平时约 {usual}", firstTime: "最近 {n} 次里第一次失败", often: "最近 {n} 次里失败了 {k} 次", every: "平时约每 {time}一次",
    duration: { s: "{n} 秒", m: "{n} 分钟", h: "{h} 小时 {m} 分钟", hOnly: "{h} 小时", d: "{d} 天 {h} 小时", dOnly: "{d} 天" },
  },
  /** 外面的机器上的容器停了、没有再起来 */
  machineContainer: { stopped: "机器 {machine} 的容器 {container} 停了，没有再起来", ran: "停之前一直开了 {time}" },
  /** 与通知里的同一组句子 */
  middleware: middlewareSaidZh,
  hardware: hardwareSaidZh,
  disk: { filling: "{host} 的盘 {mount} 快满了", left: "还剩 {left}（{pct}%）", days: "照现在的速度约 {n} 天后写满" },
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
    together: "{n} 个应用同一分钟一起坏了",
    entry: "{shared} 断了，经过它的入口从外面打不开，一共 {n} 个对象",
    dependency: "{n} 个服务一起坏了：{shared}，它变慢或出错了",
  } as Record<string, string>,
  shared: {
    database: "都调用数据库 {name}", external: "都调用集群外面的 {name}", externalHidden: "都调用集群外面的同一个地址", service: "都调用服务 {name}", node: "都在节点 {name} 上",
    release: "刚在命名空间 {name} 里一起发布过", namespace: "都在命名空间 {name} 里",
  } as Record<string, string>,
  blamedSlow: "多出来的时间大半花在{where}上",
  blamedFailing: "失败大半出在{where}上",
  blamedAt: { database: "数据库 {name} ", external: "集群外面的 {name} ", externalHidden: "集群外面的一个地址" } as Record<string, string>,
  togetherShared: "多半是同一个原因，源头还不知道；它们{shared}",
  togetherUnknown: "多半是同一个原因，源头还不知道",
  unlikeShared: "毛病不一样，可能是同一个原因，也可能是碰巧；它们{shared}",
  unlikeUnknown: "毛病不一样，可能是同一个原因，也可能是碰巧",
  left: "还有 {n} 个没好：{names}",
  dragged: "牵连 {names}",
  draggedMore: "牵连 {names} 等 {n} 个",
  kinds: {
    new_version: "新版本起不来", failing: "请求失败", slow: "变慢", no_requests: "没有请求", few_requests: "请求少了", requests_off: "请求量不对", error_logs: "错误日志多了", container: "容器出问题", restarted: "容器重启",
    event: "K8s 报的问题", node: "节点出问题", unavailable: "副本断了", no_pods: "没有 Pod", memory_killed: "内存到上限", memory_filling: "内存快满", unreachable: "从外面打不开", machine_silent: "机器没有声音", script_failed: "脚本失败", script_late: "脚本没按时跑", machine_container_stopped: "容器停了", disk_filling: "盘快满了", hardware_failing: "盘或内存要坏了", middleware_trouble: "数据库、缓存出问题", cert_expiring: "证书快到期", condition: "告警条件过线", release: "发布时出的", together: "同一分钟一起坏的", entry: "进来的路断了", dependency: "数据库或外部地址带的",
  } as Record<string, string>,
};
