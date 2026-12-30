/**
 * 总览（新界面首页）的中文文案。日文在 ui-home-ja.ts。简报的句子模板在 ui-insight-*（与每页那句共用）。
 */
export const homeZh = {
  crumb: "总览",
  cut: { title: "取不到最新的数据，不知道现在有没有出事", then: "下面是 {at} 那次取到的。" },
  partial: "这份简报有几项没读到：{parts}。",
  parts: { signals: "全站请求与延迟", incidents: "事件汇总", risk: "风险分", incident_detail: "事件详情", investigation: "调查结论", slo: "入口达标情况", freshness: "数据有多新", services: "各服务的状态" } as Record<string, string>,
  askPlaceholder: "问 AtlHyper，比如「checkout 为什么变慢了」",
  askPlaceholderNow: "问 AtlHyper 这件事",
  askAbout: "关于事件 {id}（{subject}）：{q}",
  askLocked: "提问要{need}",
  watch: { title: "值得看一眼", count: "{n} 件", more: "另外还有 {n} 件", missing: "{parts}没取到", parts: { services: "发布之后有没有变差", risk: "异常信号", slo: "入口达标情况" } as Record<string, string>, outdated: "最新的数据没有来，有没有别的要看的不知道。" },
  now: {
    pill: { live: "正在出事 · 已经 {d} · 还没好", liveNoSince: "正在出事", clearing: "正在好转 · 坏了 {d}" },
    now: "现在",
    why: "为什么",
    todo: "怎么办",
    causeNone: "还没有查过",
    earlier: "这是 {at} 那次查的，这一次还没有结论",
    gap: "还差：{s}",
    adviceNone: "没有给出建议",
    advicePending: "查完才有建议",
    see: "看怎么处理",
    figure: "{name} · {metric}",
    others: "同时还有 {n} 件",
    othersMore: "另外还有 {n} 件，去事件页看 →",
    steps: { together: "{name} 等 {n} 处同一分钟一起坏了", release: "发布了 {name}", source: "{at} · 源头", began: "{name} 开始变坏", dragged: "{name} 跟着坏", draggedMore: "{name} 等 {n} 处跟着坏", fine: "没受影响", rest: "其余 {n} 个服务", checked: "{names} 查过，没有跟着坏" },
  },
  // 各块的时间窗（长度由后端随数据给，这里只是写法）
  win: { last: "最近 {span}", now: "现在的读数", m: "{n} 分钟", h: "{n} 小时", d: "{n} 天", hm: "{h} 小时 {m} 分钟" },
  loadFailed: "简报没取到",
  unavailable: "还生成不了简报：这个集群还没有数据。",
  kpi: { rps: "对外请求", failed: "失败", p95: "P95" } as Record<string, string>,
  apps: { title: "应用", all: "依赖图 →", app: "应用", services: "服务", rps: "请求", status: "状态", unnamed: "其他", fine: "正常", one: "{name} 不正常", troubled: "{n} 个不正常", unknown: "还说不准", unsure: "另有 {n} 个还说不准", counted: "从外面进来的请求（{names}），{window}", empty: "{window}没有服务的链路数据。" },
  machines: { title: "机器", all: "节点与机器 →", some: "先列 {shown} 台，共 {n} 台 →", machine: "机器", memory: "内存", disk: "磁盘", outside: "外面", silent: "{at} 起没有声音", off: "{at} 起关着", nodesMissing: "K8s 节点的读数没取到", empty: "还没有机器的读数。" },
  recent: { title: "最近出过的事", all: "全部 →", week: "最近 7 天 {n} 起 · 全部 →", empty: "最近没有出过事。", over: "{d}后好了", live: "还没好，已经 {d}" },
  changes: { title: "最近的变更", aside: "全部 →", asideCount: "{window} {n} 条 · 全部 →", empty: "{window}没有变更。", routineOnly: "{window}只有作业跑成、自动伸缩这类平常事 {n} 条 →", emptySince: "没有变更的记录。{at} 才开始看这个集群，再往前有没有变更不知道。" },
};
