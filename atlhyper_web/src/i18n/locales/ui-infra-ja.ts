/**
 * インフラ（ノード、ノード詳細、K8s リソース）の日本語文言。形は ui-infra-zh.ts と同じ。
 */
import type { infraZh } from "./ui-infra-zh";

export const infraJa: typeof infraZh = {
  crumb: "インフラ",
  title: "インフラ",
  desc: "ノードのリソースとハードウェア、クラスター内のすべての K8s リソース。",
  tabs: {
    nodes: "ノード",
    capacity: "容量",
    workloads: "ワークロード",
    pods: "Pod",
    network: "ネットワーク",
    storage: "ストレージ",
    config: "設定",
    events: "K8s イベント",
  },
  stats: {
    cpu: "CPU",
    cpuNote: "全 {cores} コア、要求済み {pct}%",
    memory: "メモリ",
    memoryNote: "全 {total}、要求済み {pct}%",
    disk: "ディスク",
    diskNote: "全 {total}",
    pods: "Pod",
    podsUnit: "/ {capacity}",
    podsNote: "1 ノードあたり最大 {max} 個",
  },
  nodes: {
    title: "ノード",
    allOnline: "{total} 台 · すべてオンライン",
    someOffline: "{total} 台 · {online} 台オンライン",
    cols: { node: "ノード", role: "役割", cpu: "CPU", memory: "メモリ", disk: "ディスク", temp: "温度", pods: "Pod", status: "状態" },
    roles: { "control-plane": "コントロールプレーン", worker: "ワーカー" },
    status: { memory_tight: "メモリ逼迫", disk: "ディスク", ok: "正常", unknown: "測定値なし" },
    empty: "ノードのメトリクスはまだありません。",
    noReading: "—",
  },
  namespaces: {
    title: "名前空間ごと",
    aside: "リソースの使い道",
    cols: { name: "名前空間", pods: "Pod", cpu: "CPU", memory: "メモリ" },
    empty: "Pod はまだありません。",
    noReading: "測定値なし",
  },
};
