/**
 * ページ上部の一文のテンプレート（コード → 文）。形は ui-insight-zh.ts と同じ。
 */
import type { insightZh } from "./ui-insight-zh";

export const insightJa: typeof insightZh = {
  codes: {
    "infra.offline": "{offline} 台のノードがオフラインです（全 {total} 台）。",
    "infra.memory_tight": "{total} 台のノードはすべてオンライン、{node} のメモリが逼迫しています。",
    "infra.disk": "{total} 台のノードはすべてオンライン、{node} のディスクに注意が必要です。",
    "infra.ok": "{total} 台のノードはすべてオンライン、リソースには余裕があります。",
    "infra.node_memory": "メモリ使用率は {pct}% です。",
    "infra.node_disk": "メインディスクの使用率は {pct}% です。",
    "infra.pod_restarting": "その上の {pod} は {restarts} 回再起動しています。",
    "infra.usage": "CPU {cpuPct}%、メモリ {memoryPct}% を使用中です。",
    "infra.hardware": "{node} で{part}。点検をおすすめします。",
    "infra.hardware_more": "ほかに {count} 台のノードでハードウェアに注意が必要です。",
    "infra.nodes_no_reading": "{count} 台のノードで測定値がありません。",
    "node.memory_tight": "メモリ使用率が {pct}% に達しています。",
    "node.pressure_from": "負荷の原因は {pod} です。",
    "node.disk": "メインディスクの使用率が {pct}% に達しています。",
    "node.ok": "すべて正常です。",
    "node.no_reading": "このノードは現在測定値がありません。",
    "node.usage": "CPU {cpuPct}%、メモリ {memoryPct}% を使用中です。",
    "node.pod_restarting": "{pod} は {restarts} 回再起動しています。",
    "node.others_ok": "このノードのほかの {count} 個の Pod は再起動していません。",
    "node.hardware": "このノードで{part}。点検をおすすめします。",
    "node.hardware_ok": "ハードウェアの確認はすべて正常です。",
  },
  parts: {
    disk_await: "ディスクの応答が遅くなっています",
    cpu_temp: "CPU の温度が高めです",
    disk_temp: "ディスクの温度が高めです",
    other_temp: "部品の温度が高めです",
    undervolt: "電源電圧が不足しています",
    fan: "ファンに異常があります",
    cpu_freq: "CPU のクロックが下げられています",
  },
  actions: {
    view_node: "{ref} を見る",
    view_capacity: "容量を見る",
  },
  unavailable: "このページのまとめはまだ出せません。",
};
