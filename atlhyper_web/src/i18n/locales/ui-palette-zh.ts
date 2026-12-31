/**
 * 快速跳转与搜索的中文文案。日文在 ui-palette-ja.ts。
 */
export const paletteZh = {
  placeholder: "搜实体、页面，或者直接问一句话",
  groupAsk: "问 AtlHyper",
  groupPages: "跳转",
  groupEntities: "对象",
  askNew: "新建调查",
  askHint: "向 AtlHyper 提问",
  page: "页面",
  searching: "正在找……",
  searchFailed: "搜索没成功，稍后再试",
  searchNone: "没有找到匹配的对象",
  searchTooLong: "搜索词太长了，缩短一些再搜",
  searchPartial: "{what}这一类暂时没搜到（读取失败），其余结果照常",
  searchSources: { resources: "集群资源", incidents: "事件", errors: "错误" } as Record<string, string>,
  more: "还有更多，输入得更具体一些",
  subtitle: {
    service: "服务 · {namespace}",
    pod: "Pod · {namespace} · {status}",
    node: "节点",
    nodeNotReady: "节点 · 没有就绪",
    workload: "{kind} · {namespace}",
    middleware: "{kind} · {namespace}",
    ingress: "入口域名",
    incident: "事件 · {state}",
    incidentPlanned: "事件 · {state} · 计划内",
    error: "错误 · {service} · {operation}",
    errorCall: "错误 · {service} · 调用别人（路径要更高的权限才能看）",
  },
};
