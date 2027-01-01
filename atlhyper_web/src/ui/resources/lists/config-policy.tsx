"use client";

/**
 * 配置、策略与记录几类的清单：ConfigMap、Secret、ResourceQuota、LimitRange、K8s 事件。
 * ConfigMap 与 Secret 只列键名（内容要在详情里另取）；Secret 的列表本身就要 secret.read，没有权限时原地显示锁。
 * 事件的颜色按后端给的级别；其余几类后端还没给状态，不上色。
 */
import { useQuery } from "@tanstack/react-query";
import type { ConfigMapDTO, EventLog, SecretDTO } from "@/types/cluster";
import type { ResourceQuotaItem } from "@/api/resource-quota";
import type { LimitRangeItem } from "@/api/limit-range";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { useCan } from "@/hooks/useCan";
import { eventOverviewQuery } from "@/queries/cluster";
import { configMapAllQuery, secretAllQuery } from "@/queries/cluster-lists";
import { limitRangeListQuery, resourceQuotaListQuery } from "@/queries/cluster-policy";
import { ago } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import type { Tone } from "@/types/tone";
import { Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { KindTable, toneOf, type KindFilter } from "../KindTable";
import { statusTag } from "./status";

type Props = { clusterId: string; filter: KindFilter };
const mut = (v: string) => <span className="mut2">{v}</span>;
const mono = (v: string) => <span className="mono">{v}</span>;
const num = (v: number) => <span className="num">{v}</span>;
const NAME = { key: "name", width: "minmax(150px,1.3fr)" } as const;
const NS = { key: "namespace", width: "120px" } as const;
const keyList = (keys: string[] | undefined, none: string) => <span className="mono">{keys && keys.length > 0 ? keys.join(", ") : none}</span>;

export function ConfigMapList({ clusterId, filter }: Props) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const query = useQuery(configMapAllQuery(clusterId));
  return (
    <KindTable<ConfigMapDTO>
      kind="configmap"
      title={s.kinds.configmap}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "count", header: s.cols.entries, width: "48px", align: "right" },
        { key: "keys", header: s.cols.keys, width: "minmax(180px,2fr)" },
        { key: "immutable", header: s.cols.immutable, width: "64px", align: "right" },
      ]}
      toRow={(c) => ({
        key: `${c.namespace}/${c.name}`,
        ref: { namespace: c.namespace, name: c.name },
        name: c.name,
        tone: "",
        cells: { namespace: mut(c.namespace), count: num(c.dataKeys?.length ?? 0), keys: keyList(c.dataKeys, s.none), immutable: c.immutable ? s.yes : s.no },
      })}
    />
  );
}

export function SecretList({ clusterId, filter }: Props) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const can = useCan();
  const allowed = can("secret.read");
  const query = useQuery(secretAllQuery(clusterId, allowed));
  if (!allowed) {
    return (
      <Card title={s.kinds.secret} className="c12">
        <Locked need="secret.read" />
      </Card>
    );
  }
  return (
    <KindTable<SecretDTO>
      kind="secret"
      title={s.kinds.secret}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "type", header: s.cols.secretType, width: "minmax(120px,1fr)" },
        { key: "count", header: s.cols.entries, width: "48px", align: "right" },
        { key: "keys", header: s.cols.keys, width: "minmax(160px,1.6fr)" },
      ]}
      toRow={(x) => ({
        key: `${x.namespace}/${x.name}`,
        ref: { namespace: x.namespace, name: x.name },
        name: x.name,
        tone: "",
        cells: { namespace: mut(x.namespace), type: <span>{s.secretType[x.type] ?? x.type}</span>, count: num(x.dataKeys?.length ?? 0), keys: keyList(x.dataKeys, s.none) },
      })}
    />
  );
}

/** 配额用得最多的几项（后端已按占比排好、算好占比） */
const QUOTA_SHOWN = 3;
const quotaUsage = (q: ResourceQuotaItem, none: string, paren: string) =>
  q.usage.length === 0
    ? none
    : q.usage
        .slice(0, QUOTA_SHOWN)
        .map((u) => `${u.resource} ${u.used} / ${u.hard}${u.ratio !== null ? fill(paren, { text: `${Math.round(u.ratio * 100)}%` }) : ""}`)
        .join(" · ");

export function ResourceQuotaList({ clusterId, filter }: Props) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const query = useQuery(resourceQuotaListQuery(clusterId));
  return (
    <KindTable<ResourceQuotaItem>
      kind="resourcequota"
      title={s.kinds.resourcequota}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "limits", header: s.cols.limits, width: "minmax(220px,3fr)" },
        { key: "state", header: "", width: "96px", align: "right" },
      ]}
      toRow={(q) => ({
        key: `${q.namespace}/${q.name}`,
        ref: { namespace: q.namespace, name: q.name },
        name: q.name,
        tone: toneOf(q.status.tone),
        cells: { namespace: mut(q.namespace), limits: mono(quotaUsage(q, s.none, t.ui.join.paren)), state: statusTag("resourcequota", q.status, s) },
      })}
    />
  );
}

export function LimitRangeList({ clusterId, filter }: Props) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const query = useQuery(limitRangeListQuery(clusterId));
  return (
    <KindTable<LimitRangeItem>
      kind="limitrange"
      title={s.kinds.limitrange}
      query={query}
      filter={filter}
      columns={[
        { ...NAME, header: s.cols.name },
        { ...NS, header: s.cols.namespace },
        { key: "appliesTo", header: s.cols.appliesTo, width: "minmax(140px,1.5fr)" },
        { key: "entries", header: s.cols.entries, width: "56px", align: "right" },
      ]}
      toRow={(l) => ({
        key: `${l.namespace}/${l.name}`,
        ref: { namespace: l.namespace, name: l.name },
        name: l.name,
        tone: "",
        cells: { namespace: mut(l.namespace), appliesTo: mono(l.items.map((i) => i.type).join(", ") || s.none), entries: num(l.items.length) },
      })}
    />
  );
}

const SEVERITY_TONE: Record<string, Tone> = { critical: "crit", error: "crit", warning: "warn", info: "" };

export function EventList({ clusterId, filter }: Props) {
  const { t } = useI18n();
  const s = t.ui.resources;
  const now = useNow(30_000);
  // 只用事件行；统计卡片属于旧界面
  const overview = useQuery(eventOverviewQuery(clusterId));
  const query = useQuery({ ...eventOverviewQuery(clusterId), select: (d) => ({ items: d.rows, collection: d.collection }) });
  return (
    <KindTable<EventLog>
      kind="event"
      title={s.kinds.event}
      query={query}
      filter={filter}
      total={overview.data?.total}
      columns={[
        { key: "time", header: s.cols.time, width: "80px" },
        { key: "severity", header: s.cols.severity, width: "64px" },
        { key: "name", header: s.cols.object, width: "minmax(150px,1.3fr)" },
        { key: "reason", header: s.cols.reason, width: "minmax(100px,1fr)" },
        { key: "message", header: s.cols.message, width: "minmax(200px,2.5fr)" },
        { key: "count", header: s.cols.count, width: "56px", align: "right" },
      ]}
      toRow={(e) => {
        const tone = SEVERITY_TONE[e.severity] ?? "";
        return {
          key: `${e.namespace}/${e.kind}/${e.name}/${e.reason}/${e.eventTime}`,
          namespace: e.namespace,
          name: `${e.kind}/${e.name}`,
          tone,
          cells: {
            time: <span className="num">{ago(e.eventTime, now, t.ui.time.ago) || s.none}</span>,
            severity: <Tag tone={tone}>{s.severity[e.severity] ?? e.severity}</Tag>,
            reason: <span title={e.reason}>{s.eventReason[e.reason] ?? e.reason}</span>,
            message: <span className="mut2">{e.message}</span>,
            count: <span className={`num${e.count > 1 ? " hot" : ""}`}>× {e.count}</span>,
          },
        };
      }}
    />
  );
}
