/**
 * 集群底层各项（Pod 网络、磁盘、etcd、DNS）的原因码 → 话；与后端 aiops 的那一份逐条相同（后端测试核对）
 */
export const platformReasonsZh: Record<string, string> = {
  pods_unreachable: "节点本身是通的，上面的 Pod 连不上",
  node_isolated: "和其他节点之间不通",
  write_slow: "写入变慢",
  write_stalled: "写入几乎卡住",
  etcd_failed: "没答",
  etcd_slow: "答得很慢",
  api_unreachable: "API server 连不上",
  api_unhealthy: "API server 不正常，不是 etcd",
  dns_one_pod: "有的 Pod 答不上来",
  dns_all: "全都答不上来",
  dns_slow: "答得很慢",
  dns_service: "Service 地址不答",
  dns_on_bad_node: "不答的 Pod 在这台节点上",
  api_beyond_break: "别的节点上的 API server 也连不上",
};

export const platformReasonsJa: Record<string, string> = {
  pods_unreachable: "ノード自体には届くが、その上の Pod に接続できない",
  node_isolated: "ほかのノードとの間が不通",
  write_slow: "書き込みが遅い",
  write_stalled: "書き込みがほぼ停止",
  etcd_failed: "応答なし",
  etcd_slow: "応答が遅い",
  api_unreachable: "API server に接続できない",
  api_unhealthy: "API server が異常（etcd 以外）",
  dns_one_pod: "一部の Pod が正しく応答しない",
  dns_all: "すべて正しく応答しない",
  dns_slow: "応答が遅い",
  dns_service: "Service のアドレスが応答しない",
  dns_on_bad_node: "応答しない Pod がこのノード上にある",
  api_beyond_break: "ほかのノードの API server にも接続できない",
};

export const platformReasonsEn: Record<string, string> = {
  pods_unreachable: "the node is reachable but its Pods aren’t",
  node_isolated: "can’t reach other nodes",
  write_slow: "writes slowed down",
  write_stalled: "writes almost stopped",
  etcd_failed: "no answer",
  etcd_slow: "very slow answers",
  api_unreachable: "can’t reach the API server",
  api_unhealthy: "the API server has a problem, not etcd",
  dns_one_pod: "some Pods don’t answer correctly",
  dns_all: "none of the Pods answer correctly",
  dns_slow: "very slow answers",
  dns_service: "the Service address doesn’t answer",
  dns_on_bad_node: "the Pod that doesn’t answer is on this node",
  api_beyond_break: "the API server on other nodes can’t be reached either",
};
