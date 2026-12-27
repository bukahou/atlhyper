/**
 * 链路列表与一条链路的中文文案。日文在 ui-traces-ja.ts。
 */
import type { components } from "@/types/api.gen";

type Schemas = components["schemas"];

export const tracesZh = {
  crumb: "链路",
  title: "链路",
  desc: "一条请求经过了哪些服务、每一段花了多久。",
  filters: {
    service: "服务",
    duration: "耗时",
    any: "不限",
    over: { "100": "100 毫秒以上", "500": "500 毫秒以上", "1000": "1 秒以上" } as Record<string, string>,
    // 选了耗时之后：顶上四个数与「慢请求和全部请求差在哪」仍按全部请求算（服务统计不分耗时），只有散点与清单按耗时筛
    scope: "顶上四个数与「慢请求和全部请求差在哪」按这个服务这段时间的全部请求算，不按耗时筛；下面的点与请求清单只看{over}的。",
  },
  stats: {
    requests: "请求数",
    requestsUnit: "条",
    error: "出错",
    p95: "P95",
    slowest: "最慢的一段",
    slowestNote: "占 {pct}% 的时间",
    noSlowest: "没有下游",
    window: "{service} · 这个时间范围",
  },
  // 没选服务时：先列有问题的，都没有时列最慢的（后端判，pick 说是哪一种）
  problems: {
    all: "全部服务，先列有问题的",
    sub: "失败的和比平时慢的，越靠上越慢。点一个点打开那条链路",
    hint: "失败的在前，然后是比平时慢的，最后是调用方的问题（4xx、AI 调工具被退回重来的）",
    none: "没有失败的，也没有比平时慢的；下面是最慢的",
    busiest: "上面那句、四个数和「慢请求和全部请求差在哪」说的是请求最多的 {service}；选了服务就换成它的。",
  },
  scatter: { title: "每个点是一条请求", sub: "越靠上越慢。点一个点打开那条链路", subSlowest: "只画了这段时间耗时最长的 {count} 条，越靠上越慢。点一个点打开那条链路", ok: "成功", error: "出错" },
  list: {
    title: "请求",
    hint: "慢的排在前面",
    time: "时间",
    operation: "接口",
    through: "经过",
    throughText: "{services} 个服务 · {spans} 段",
    duration: "耗时",
    ok: "成功",
    slower: "比平时慢",
    error: "出错",
    empty: "这个时间范围里没有符合条件的请求。",
  },
  overviewEmpty: "这个时间范围里没有服务端的链路。",
  compare: {
    title: "慢请求和全部请求差在哪",
    counts: "慢的 {slow} 条，全部 {all} 条（慢 = 超过 P95）",
    slow: "慢的请求里占多少",
    all: "全部请求里占多少",
    lowSample: "慢请求不到 5 条，只能参考。",
    empty: "现在没有慢请求可以比。",
    same: "慢请求和全部请求没有明显的差别。",
  },
  detail: {
    meta: "{time} · 总耗时 {duration} · 经过 {services} 个服务、{spans} 段",
    ask: "问 AtlHyper",
    waterfall: "每一段花了多久",
    waterfallSub: "缩进表示谁调用谁，点一段看它的详情",
    // 连着重复的同一种操作合成一行
    repeat: "× {n}，最慢 {slowest}",
    repeatHide: "收起这 {n} 段",
    // 事件页默认只画最费时的一条路
    otherSpans: "另外 {n} 段，一共 {ms}，点开看",
    onlySlowPath: "只看最费时的一条路",
    oldAgent: "这个集群的 Station 或 v3 的 Agent 版本较旧，没有排好的层级，按时间顺序列出。",
    selected: "选中的这一段",
    fields: { operation: "操作", spanName: "段名", kind: "类型", service: "服务", peer: "调的是谁", rpc: "远程调用", start: "开始", startText: "请求开始后 {ms}", duration: "耗时", status: "结果", statusCode: "状态码 {code}", db: "数据库", http: "HTTP", error: "错误", statusMessage: "状态信息", errorSource: "异常来自", stacktrace: "调用栈" },
    // 错误证据来自哪里（后端给码）；trace_log 是同一条链路里别的日志，只作旁证
    errorSources: { span_event: "span 事件", log_record: "这一段的日志记录", status_message: "只有状态", trace_log: "同一条链路的日志（旁证）" } satisfies Record<NonNullable<Schemas["APMSpanError"]["source"]>, string> as Record<NonNullable<Schemas["APMSpanError"]["source"]>, string>,
    errorSourceService: "{source} · {service}",
    kinds: { Server: "处理请求", Client: "调用别人", Internal: "内部步骤", Producer: "发消息", Consumer: "收消息" } as Record<string, string>,
    ok: "成功",
    failed: "出错",
    logs: "这条请求的日志",
    noLogs: "这条请求没有日志。",
    notFound: "找不到这条链路（可能已经过了保留期）。",
  },
};
