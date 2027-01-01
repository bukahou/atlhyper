"use client";

/**
 * Pod 与 Service 的清单。Pod 的状态文字按后端给的原因代码与阶段出中日文；Service 后面的 Pod 取自 EndpointSlice。
 */
import { useQuery } from "@tanstack/react-query";
import type { PodItem, ServiceItem } from "@/types/cluster";
import { useI18n } from "@/i18n/context";
import { resourceListQuery } from "@/queries/cluster-lists";
import { capitalized } from "@/lib/format/template";
import { spanText } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import type { Tone } from "@/types/tone";
import { Tag } from "@/ui/primitives/basic";
import { KindTable, toneOf, type KindFilter } from "../KindTable";
import { statusTag } from "./status";

type Props = { clusterId: string; filter: KindFilter };
const LEVEL_TONE: Record<string, Tone> = { error: "crit", warning: "warn", success: "ok" };
const mut = (v: string) => <span className="mut2">{v}</span>;

export function PodList({ clusterId, filter }: Props) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const p = t.ui.infra.node.pods;
  const query = useQuery(resourceListQuery("pod", clusterId));
  const now = useNow(60_000);
  return (
    <KindTable<PodItem>
      kind="pod"
      title={s.kinds.pod}
      query={query}
      filter={filter}
      columns={[
        { key: "name", header: s.cols.name, width: "minmax(170px,1.5fr)" },
        { key: "namespace", header: s.cols.namespace, width: "110px" },
        { key: "status", header: s.cols.status, width: "minmax(100px,.9fr)", wrap: true },
        { key: "restarts", header: s.cols.restarts, width: "48px", align: "right" },
        { key: "cpu", header: s.cols.cpu, width: "56px", align: "right" },
        { key: "memory", header: s.cols.memory, width: "84px", align: "right" },
        { key: "node", header: s.cols.node, width: "minmax(90px,1fr)" },
        { key: "age", header: s.cols.age, width: "64px", align: "right" },
      ]}
      toRow={(pod) => {
        const tone = LEVEL_TONE[pod.statusLevel] ?? "";
        const text = capitalized((pod.statusReason && p.reasons[pod.statusReason]) || p.phases[pod.phase] || pod.phase);
        return {
          key: `${pod.namespace}/${pod.name}`,
          ref: { namespace: pod.namespace, name: pod.name },
          name: pod.name,
          tone,
          cells: {
            namespace: mut(pod.namespace),
            status: <Tag tone={tone === "ok" ? "" : tone}>{text}</Tag>,
            restarts: <span className={`num${pod.restarts > 0 ? " hot" : ""}`}>{pod.restarts}</span>,
            cpu: <span className="num">{pod.cpuText}</span>,
            memory: <span className="num">{pod.memoryText}</span>,
            node: <span className="mono">{pod.node || s.none}</span>,
            age: <span className="num">{pod.startTime ? spanText((now.getTime() - Date.parse(pod.startTime)) / 1000, t.ui.time.span) : s.none}</span>,
          },
        };
      }}
    />
  );
}

export function ServiceList({ clusterId, filter }: Props) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const query = useQuery(resourceListQuery("service", clusterId));
  return (
    <KindTable<ServiceItem>
      kind="service"
      title={s.kinds.service}
      query={query}
      filter={filter}
      columns={[
        { key: "name", header: s.cols.name, width: "minmax(150px,1.3fr)" },
        { key: "namespace", header: s.cols.namespace, width: "110px" },
        { key: "type", header: s.cols.type, width: "96px" },
        { key: "clusterIP", header: s.cols.clusterIP, width: "minmax(110px,1fr)" },
        { key: "ports", header: s.cols.ports, width: "minmax(120px,1.2fr)" },
        { key: "backends", header: s.cols.backends, width: "80px", align: "right" },
        { key: "state", header: "", width: "minmax(110px,1fr)", align: "right" },
      ]}
      toRow={(svc) => {
        const pods = svc.pods;
        return {
          key: `${svc.namespace}/${svc.name}`,
          ref: { namespace: svc.namespace, name: svc.name },
          name: svc.name,
          tone: toneOf(svc.status.tone),
          cells: {
            state: statusTag("service", svc.status, s),
            namespace: mut(svc.namespace),
            type: <span className="mut2">{svc.type}</span>,
            clusterIP: <span className="mono">{svc.clusterIP || s.none}</span>,
            ports: <span className="mono">{svc.ports || s.none}</span>,
            backends: <span className="num">{pods ? `${pods.ready} / ${pods.total}` : s.none}</span>,
          },
        };
      }}
    />
  );
}
