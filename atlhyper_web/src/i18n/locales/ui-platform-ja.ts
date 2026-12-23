/**
 * 基础设施页「集群底层」那一块的文案。说法代码与参数由后端给（PlatformRow.text），这里按代码写成句子；
 * 与中文同一组代码
 */
import type { PlatformCode, PlatformRowKey } from "@/types/platform";

export const platformJa = {
  title: "クラスタの土台",
  /** 四行都正常时收成一行 */
  fine: "クラスタの土台は正常",
  seenFrom: "{node} から確認",
  openIncident: "インシデントを見る",
  /** 参数为空时的叫法：API server 对不上节点、不知道 Agent 在哪台 */
  unnamedNode: "コントロールプレーン",
  unnamedFrom: "Agent のノード",
  /** 主控が旧版でこの API がないとき */
  oldMaster: "クラスタの土台：主制御が旧バージョンのため、まだ確認していません",
  tones: { ok: "正常", warn: "注意", crit: "異常", unknown: "不明" },
  rows: { node_network: "ノード間", disk_write: "ディスク書き込み", etcd: "etcd", dns: "クラスタ DNS" } as Record<PlatformRowKey, string>,
  words: {
    "platform.unknown.no_snapshot": "このクラスタのスナップショットをまだ受け取っていません",
    "platform.unknown.old_agent": "このクラスタの Agent は旧バージョンでこの項目を確認しません。Agent の更新が必要です",
    "platform.unknown.starting": "Agent の起動直後で、最初の確認がまだ終わっていません",
    "platform.unknown.stale": "{minutes} 分間、新しい確認結果がありません",
    "platform.network.ok": "{nodes} 台のノード上の Pod すべてに接続できます",
    "platform.network.pending": "{from} から {node} 上の Pod に接続できません（{rounds} 回目、{need} 回続くと問題とみなします）",
    "platform.network.broken": "{from} から {node} 上の Pod に接続できません。ノード自体には届きます",
    "platform.network.broken_more": "{from} から {node} など {count} 台のノード上の Pod に接続できません。ノード自体には届きます",
    "platform.network.isolated": "{from} とほかのノードの間が不通です（Agent はこのノードにあります）",
    "platform.network.node_unreachable": "{from} から {node} にノードごと接続できません",
    "platform.network.node_away": "{node} は NotReady か復帰直後のため、その上の Pod はまだ判定しません",
    "platform.network.no_target": "{node} には接続を試せる Pod がありません",
    "platform.network.never_connected": "{node}：{since} の Agent 起動以来、その上の Pod に一度も接続できていません。ネットワークポリシーで拒否されているか、ずっと壊れている可能性があります",
    "platform.network.one_namespace": "{node}：接続できない Pod がすべて同じ名前空間にあり、ネットワークポリシーの可能性があります",
    "platform.network.blocked": "{from} からはどのノードの Pod にも（同じノードの Pod にも）接続できません。ネットワークポリシーで Agent が拒否されている可能性が高いです",
    "platform.network.single_node": "ノードが 1 台だけのため、対象がありません",
    "platform.disk.ok": "最も遅いのは {node} の {device} で、書き込みは平均 {ms}",
    "platform.disk.idle": "どのディスクもほとんど書き込みがありません",
    "platform.disk.pending": "{node} の {device} の書き込みが平均 {ms}。もう少し様子を見ます",
    "platform.disk.slow": "{node} の {device} の書き込みに平均 {ms} かかっています",
    "platform.disk.slow_more": "{node} の {device} の書き込みに平均 {ms} かかっています。ほかに {more} 台のディスクも遅い状態です",
    "platform.disk.no_data": "ノードのメトリクスがありません",
    "platform.etcd.ok": "{count} 台の API server の etcd がすべて応答しています。最も遅くて {ms}",
    "platform.etcd.pending": "{node} の etcd が異常です（{rounds} 回目、{need} 回続くと問題とみなします）",
    "platform.etcd.failed": "{node} の API server によると etcd が応答していません",
    "platform.etcd.slow": "{node} の etcd の応答が遅い：{ms}",
    "platform.etcd.api_unreachable": "{node} の API server に接続できません",
    "platform.etcd.api_unhealthy": "{node} の API server が異常を報告しています（etcd ではありません）",
    "platform.etcd.majority": "{total} 台の API server のうち {bad} 台で etcd が異常です",
    "platform.etcd.node_down": "{node} は NotReady か復帰直後のため、その etcd はまだ判定しません",
    "platform.etcd.no_endpoints": "API server のアドレスが見つかりません",
    "platform.etcd.forbidden": "Agent に API server のヘルスチェックを読む権限がありません",
    "platform.etcd.never_answered": "{since} の Agent 起動以来、API server が一度も応答していません",
    "platform.dns.ok": "{count} 個の DNS Pod がすべて応答しています。最も遅くて {ms}",
    "platform.dns.pending": "{target} が応答しません（{rounds} 回目、{need} 回続くと問題とみなします）",
    "platform.dns.one_pod": "{total} 個の DNS Pod のうち {bad} 個が応答しません（{target}）。一部の問い合わせが遅くなる可能性があります",
    "platform.dns.all": "クラスタ DNS がまったく応答しません。名前でクラスタ内のサービスを見つけられません",
    "platform.dns.service": "DNS の Pod はすべて応答しますが、Service のアドレスでは応答しません",
    "platform.dns.on_bad_node": "{target} が応答しません。問題の起きている {node} 上にあります",
    "platform.dns.no_endpoints": "クラスタ DNS が見つかりません",
    "platform.dns.no_domain": "クラスタドメインを特定できません",
    "platform.dns.never_answered": "{since} の Agent 起動以来、DNS が一度も応答していません",
  } as Record<PlatformCode, string>,
};
