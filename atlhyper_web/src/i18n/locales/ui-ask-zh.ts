/**
 * 调查（向 AtlHyper 提问）的中文文案。日文在 ui-ask-ja.ts。
 */
export const askZh = {
  crumb: "调查",
  aitag: "AtlHyper",
  title: "想查点什么？",
  desc: "直接用一句话问。我会去查指标、链路、日志和 K8s 事件，把结论和依据一起给你。",
  placeholder: "比如「checkout 为什么变慢了？」",
  followUp: "接着问，比如「该怎么处理？」",
  send: "发送",
  stop: "停止",
  recent: "最近的调查",
  recentMeta: "{time} · {n} 条消息",
  noRecent: "还没有调查过。",
  notReady: "AI 还没配置好（没给对话分配模型），先到设置里配置。",
  settings: "去设置",
  suggestions: [
    { icon: "alert", q: "现在有什么需要我注意的？", sub: "看风险最高的实体和进行中的事件" },
    { icon: "clock", q: "过去 24 小时出过什么事？", sub: "按时间列出事件和处理结果" },
    { icon: "server", q: "哪个节点最吃紧？", sub: "看 CPU、内存、磁盘和温度" },
    { icon: "gauge", q: "本周错误预算还剩多少？", sub: "逐个入口算可用性和余量" },
  ],
  figure: {
    chain: "故障链",
    openIncident: "打开事件 →",
    series: "{name} · {metric}",
    open: "打开 →",
    empty: "这段时间没有数据。",
    metrics: { "node.memory": "内存使用率", "node.cpu": "CPU 使用率", "service.p95": "P95 延迟" } as Record<string, string>,
  },
  thread: {
    meta: "{time} · 查了 {n} 处数据",
    metaNoTools: "{time}",
    steps: "查了 {n} 处数据",
    running: "正在查…",
    failed: "执行失败",
    answer: "结论",
    stopped: "已停止生成。",
    notFound: "找不到这个调查。",
    usage: "{rounds} 轮 · {tools} 次查询 · {tokens} tokens",
  },
};
