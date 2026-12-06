"use client";

/**
 * HPA（工作负载）与 HTTPRoute（网络）两类的清单：后端从快照取、已转成列表项；两类都没有正常与否之分，名字前不带颜色。
 * 抽屉没有单独的详情接口，用清单里这一行的各列。
 */
import { useQuery } from "@tanstack/react-query";
import type { HPAItem, HTTPRouteItem } from "@/api/scaling-routing";
import { useI18n } from "@/i18n/context";
import { hpaListQuery, httpRouteListQuery } from "@/queries/cluster-policy";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { KindTable, type KindFilter } from "../KindTable";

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
          parents: monoList(r.parents),
          backends: monoList(r.backends),
          accepted: r.accepted === null ? mut("—") : r.accepted ? s.yes : <span className="hot">{s.no}</span>,
        },
      })}
    />
  );
}
