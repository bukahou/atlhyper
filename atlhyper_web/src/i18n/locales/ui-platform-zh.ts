/**
 * 基础设施页「集群底层」那一块的文案。说法代码与参数由后端给（PlatformRow.text），这里按代码写成句子；
 * 中文与后端给模型读的那一份逐条相同（后端测试核对）
 */
import type { PlatformCode, PlatformRowKey } from "@/types/platform";

export const platformZh = {
  title: "集群底层",
  /** 四行都正常时收成一行 */
  fine: "集群底层正常",
  seenFrom: "从 {node} 看",
  openIncident: "看事件",
  /** 参数为空时的叫法：API server 对不上节点、不知道 Agent 在哪台 */
  unnamedNode: "控制面",
  unnamedFrom: "Agent 那台",
  /** 主控是旧版、没有这个接口时 */
  oldMaster: "集群底层：主控是旧版，还不看这一项",
  tones: { ok: "正常", warn: "留意", crit: "出事", unknown: "不知道" },
  rows: { node_network: "节点之间", disk_write: "磁盘写入", etcd: "etcd", dns: "集群 DNS" } as Record<PlatformRowKey, string>,
  words: {
    "platform.unknown.no_snapshot": "还没有收到这个集群的快照",
    "platform.unknown.old_agent": "这个集群的 Agent 是旧版，不查这一项，要升级 Agent",
    "platform.unknown.starting": "Agent 刚启动，第一轮还没查完",
    "platform.unknown.stale": "已经 {minutes} 分钟没有新的检查结果",
    "platform.network.ok": "{nodes} 台节点上的 Pod 都连得上",
    "platform.network.pending": "从 {from} 连不上 {node} 上的 Pod，已经 {rounds} 轮，满 {need} 轮算出事",
    "platform.network.broken": "从 {from} 连不上 {node} 上的 Pod，节点本身是通的",
    "platform.network.broken_more": "从 {from} 连不上 {node} 等 {count} 台节点上的 Pod，节点本身是通的",
    "platform.network.isolated": "{from} 和其他节点之间不通（Agent 在这台上）",
    "platform.network.node_unreachable": "从 {from} 连不上 {node}，整台都不通",
    "platform.network.node_away": "{node} 不就绪或刚回来，先不判它上面的 Pod",
    "platform.network.no_target": "{node} 上没有能拿来试连的 Pod",
    "platform.network.never_connected": "{node}：从 {since} Agent 启动起，一次都没连上过它上面的 Pod；可能是网络策略不让连，也可能一直坏着",
    "platform.network.one_namespace": "{node}：连不上的 Pod 都在同一个命名空间，可能是网络策略",
    "platform.network.blocked": "从 {from} 哪台上的 Pod 都连不上，连自己这台上的也是，多半是网络策略不让 Agent 连",
    "platform.network.single_node": "只有一台节点，没有别的可连",
    "platform.disk.ok": "最慢的是 {node} 的 {device}，写入平均 {ms}",
    "platform.disk.idle": "各台的盘都没怎么写",
    "platform.disk.pending": "{node} 的 {device} 写入平均要 {ms}，再看一会儿",
    "platform.disk.slow": "{node} 的 {device} 写入平均要 {ms}",
    "platform.disk.slow_more": "{node} 的 {device} 写入平均要 {ms}，另外还有 {more} 块盘也慢",
    "platform.disk.no_data": "没有节点指标",
    "platform.etcd.ok": "{count} 个 API server 的 etcd 都答得上，最慢 {ms}",
    "platform.etcd.pending": "{node} 的 etcd 不正常，已经 {rounds} 轮，满 {need} 轮算出事",
    "platform.etcd.failed": "{node} 上的 API server 说 etcd 没答",
    "platform.etcd.slow": "{node} 上的 etcd 答得很慢：{ms}",
    "platform.etcd.api_unreachable": "{node} 上的 API server 连不上",
    "platform.etcd.api_unhealthy": "{node} 上的 API server 说自己不正常，不是 etcd 的事",
    "platform.etcd.majority": "{total} 个 API server 里有 {bad} 个的 etcd 不正常",
    "platform.etcd.node_down": "{node} 不就绪或刚回来，它上面的 etcd 先不判",
    "platform.etcd.no_endpoints": "找不到 API server 的地址",
    "platform.etcd.forbidden": "Agent 没有权限问 API server 的健康状态",
    "platform.etcd.never_answered": "从 {since} Agent 启动起，API server 一次都没答过",
    "platform.dns.ok": "{count} 个 DNS 的 Pod 都答得上，最慢 {ms}",
    "platform.dns.pending": "{target} 不答，已经 {rounds} 轮，满 {need} 轮算出事",
    "platform.dns.one_pod": "{total} 个 DNS 的 Pod 里有 {bad} 个不答（{target}）：一部分查询可能会慢",
    "platform.dns.all": "集群 DNS 全都不答：按名字找不到集群里的服务",
    "platform.dns.service": "每个 DNS 的 Pod 都答，走 Service 地址不答",
    "platform.dns.on_bad_node": "{target} 不答，它在出事的 {node} 上",
    "platform.dns.no_endpoints": "找不到集群的 DNS",
    "platform.dns.no_domain": "认不出集群域名",
    "platform.dns.never_answered": "从 {since} Agent 启动起，DNS 一次都没答过",
  } as Record<PlatformCode, string>,
};
