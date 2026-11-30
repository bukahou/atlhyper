/**
 * 基础设施（节点、节点详情、K8s 资源）的中文文案。日文在 ui-infra-ja.ts。
 */
export const infraZh = {
  crumb: "基础设施",
  title: "基础设施",
  desc: "节点的资源和硬件，以及集群里所有的 K8s 资源。",
  tabs: {
    nodes: "节点",
    capacity: "容量",
    workloads: "工作负载",
    pods: "Pod",
    network: "网络",
    storage: "存储",
    config: "配置",
    events: "K8s 事件",
  },
  stats: {
    cpu: "CPU",
    cpuNote: "共 {cores} 核，已申请 {pct}%",
    memory: "内存",
    memoryNote: "共 {total}，已申请 {pct}%",
    disk: "磁盘",
    diskNote: "共 {total}",
    pods: "Pod",
    podsUnit: "/ {capacity}",
    podsNote: "1 个节点最多 {max} 个",
  },
  nodes: {
    title: "节点",
    allOnline: "{total} 个 · 都在线",
    someOffline: "{total} 个 · {online} 个在线",
    cols: { node: "节点", role: "角色", cpu: "CPU", memory: "内存", disk: "磁盘", temp: "温度", pods: "Pod", status: "状态" },
    roles: { "control-plane": "控制面", worker: "工作节点" } as Record<string, string>,
    status: { memory_tight: "内存吃紧", disk: "磁盘", ok: "正常", unknown: "没有读数" } as Record<string, string>,
    empty: "还没有节点的指标。",
    noReading: "—",
  },
  namespaces: {
    title: "按命名空间",
    aside: "资源用在哪",
    cols: { name: "命名空间", pods: "Pod", cpu: "CPU", memory: "内存" },
    empty: "还没有 Pod。",
    noReading: "没有读数",
  },
};
