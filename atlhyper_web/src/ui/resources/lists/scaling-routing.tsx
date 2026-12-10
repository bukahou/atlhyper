"use client";

/**
 * HPA（工作负载）、Gateway 与 HTTPRoute（网络）的清单：后端从快照取、已转成列表项。HPA 与 HTTPRoute 没有正常与否之分，名字前不带颜色；
 * Gateway 的状态色由后端给。抽屉没有单独的详情接口，用清单里这一行的各列。HTTPRoute「挂在」一列点了打开那个 Gateway 的抽屉。
 */
import { useQuery } from "@tanstack/react-query";
import type { GatewayItem, HPAItem, HTTPRouteItem } from "@/api/scaling-routing";
import { useI18n } from "@/i18n/context";
import { gatewayListQuery, hpaListQuery, httpRouteListQuery } from "@/queries/cluster-policy";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { UiLink } from "@/ui/primitives/basic";
import { paths } from "@/ui/paths";
import { KindTable, toneOf, type KindFilter } from "../KindTable";
import { gatewayListenerText, parentRef } from "../gateway-text";

type Props = { clusterId: string; filter: KindFilter };
const NAME = { key: "name", width: "minmax(150px,1.3fr)" } as const;
const NS = { key: "namespace", width: "120px" } as const;
const mut = (v: string) => <span className="mut2">{v}</span>;
const monoList = (v: string[]) => <span className="mono">{v.length > 0 ? v.join(", ") : "—"}</span>;

export function HPAList({ clusterId, filter }: Props) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const now = useNow(60_000);
  const query = useQuery(hpaListQuery(clusterId));
  return (
    <KindTable<HPAItem>
      kind="hpa"
      title={s.kinds.hpa}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "target", header: s.cols.target, width: "minmax(140px,1.2fr)" },
        { key: "replicas", header: s.cols.replicas, width: "minmax(110px,1fr)" },
        { key: "metrics", header: s.cols.metrics, width: "minmax(110px,1fr)" },
        { key: "lastScale", header: s.cols.lastScale, width: "110px", align: "right" },
      ]}
      toRow={(h) => ({
        key: `${h.namespace}/${h.name}`,
        ref: { namespace: h.namespace, name: h.name },
        name: h.name,
        tone: "",
        cells: {
          namespace: mut(h.namespace),
          target: <span className="mono">{h.target}</span>,
          replicas: <span className="num">{fill(s.hpaReplicas, { current: h.currentReplicas, desired: h.desiredReplicas, min: h.minReplicas, max: h.maxReplicas })}</span>,
          metrics: <span className="mono">{h.metrics.length > 0 ? h.metrics.map((m) => `${m.name} ${m.target}`).join(", ") : "—"}</span>,
          lastScale: h.lastScaleTime ? <span className="num">{shortDateTime(h.lastScaleTime, now)}</span> : mut(s.hpaNeverScaled),
        },
      })}
    />
  );
}

export function HTTPRouteList({ clusterId, filter }: Props) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const query = useQuery(httpRouteListQuery(clusterId));
  return (
    <KindTable<HTTPRouteItem>
      kind="httproute"
      title={s.kinds.httproute}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "hostnames", header: s.cols.host, width: "minmax(150px,1.4fr)" },
        { key: "parents", header: s.cols.gateway, width: "minmax(110px,1fr)" },
        { key: "backends", header: s.cols.backend, width: "minmax(130px,1.2fr)" },
        { key: "accepted", header: s.cols.accepted, width: "72px", align: "right" },
      ]}
      toRow={(r) => ({
        key: `${r.namespace}/${r.name}`,
        ref: { namespace: r.namespace, name: r.name },
        name: r.name,
        tone: "",
        cells: {
          namespace: mut(r.namespace),
          hostnames: monoList(r.hostnames),
          parents: <GatewayLinks parents={r.parents} />,
          backends: monoList(r.backends),
          accepted: r.accepted === null ? mut("—") : r.accepted ? s.yes : <span className="hot">{s.no}</span>,
        },
      })}
    />
  );
}

/** HTTPRoute 挂在的 Gateway：每个都能点开那个 Gateway 的抽屉（点链接不触发这一行自己的抽屉） */
function GatewayLinks({ parents }: { parents: string[] }) {
  if (parents.length === 0) return <span className="mono">—</span>;
  return (
    // 点链接不冒泡到这一行（这一行点了是开 HTTPRoute 自己的抽屉）
    <span className="mono" onClick={(e) => e.stopPropagation()}>
      {parents.map((p, i) => {
        const ref = parentRef(p);
        return (
          <span key={p}>
            {i > 0 && ", "}
            {ref ? <UiLink href={paths.resources("gateway", ref)}>{p}</UiLink> : p}
          </span>
        );
      })}
    </span>
  );
}

export function GatewayList({ clusterId, filter }: Props) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const items = useQuery({ ...gatewayListQuery(clusterId), select: (d) => d.items });
  const notCollected = useQuery({ ...gatewayListQuery(clusterId), select: (d) => d.notCollected }).data === true;
  return (
    <KindTable<GatewayItem>
      kind="gateway"
      title={s.kinds.gateway}
      query={items}
      filter={filter}
      empty={notCollected ? s.gatewayNotCollected : undefined}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "listeners", header: s.cols.listeners, width: "minmax(170px,1.5fr)" },
        { key: "certificates", header: s.cols.certificates, width: "minmax(130px,1.1fr)" },
        { key: "attachedRoutes", header: s.cols.attachedRoutes, width: "64px", align: "right" },
        { key: "age", header: s.cols.age, width: "80px", align: "right" },
      ]}
      toRow={(g) => ({
        key: `${g.namespace}/${g.name}`,
        ref: { namespace: g.namespace, name: g.name },
        name: g.name,
        tone: toneOf(g.tone),
        cells: {
          namespace: mut(g.namespace),
          listeners: <span className="mono">{g.listeners.length > 0 ? g.listeners.map((l) => gatewayListenerText(l, s)).join(", ") : "—"}</span>,
          certificates: monoList(g.certificates),
          attachedRoutes: <span className="num">{g.attachedRoutes}</span>,
          age: <span className="num mut2">{g.age}</span>,
        },
      })}
    />
  );
}
