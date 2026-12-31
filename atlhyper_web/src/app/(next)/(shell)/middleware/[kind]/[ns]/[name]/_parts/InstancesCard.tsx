"use client";

/** 各实例：角色、谁是主、怎样、内存、连接、在忙什么、落后多少、盘。主在前（后端排）；一样都没有的列不画，点一行看那个 Pod */
import type { MiddlewareInstance, MiddlewareSystem, MiddlewareUsage } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import { grouped } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { toneOf } from "@/ui/middleware/SystemsTable";
import { isPrimary, primaryText, replicationText, statusText, workText } from "@/ui/middleware/texts";
import { paths } from "@/ui/paths";
import { Dot, MeterValue, Tag } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { Table, type Column } from "@/ui/primitives/table";
import { StaleMark } from "@/ui/states/Stale";

export function InstancesCard({ system: x }: { system: MiddlewareSystem }) {
  const { t } = useI18n();
  const s = t.ui.middleware;
  const c = s.instances;
  if (x.instances.length === 0) return null;
  const usage = (u: MiddlewareUsage | null, text: (n: number) => string) => {
    if (!u) return null;
    if (u.limit === null || u.pct === null) return <span className="num">{text(u.used)}</span>;
    return <MeterValue value={u.pct}>{fill(c.usedOf, { used: text(u.used), limit: text(u.limit) })}</MeterValue>;
  };
  const cells = (i: MiddlewareInstance) => {
    const work = workText(i, s, t.ui.services.units);
    const primary = primaryText(i, s);
    const behind = replicationText(i, s);
    return {
      pod: (
        <span className="nm">
          <Dot tone={toneOf(i.status.tone)} />
          <b className="mono">{i.pod}</b>
          <small className="mut2">{c.roles[i.role] ?? i.role}</small>
          {primary && <Tag line strong={isPrimary(i) === true}>{primary}</Tag>}
        </span>
      ),
      state: <span className={i.status.tone === "ok" ? "mut2" : undefined}>{statusText(i.status.code, s)}</span>,
      memory: usage(i.memory, (n) => formatBytes(n, 1)),
      connections: usage(i.connections, (n) => grouped(Math.round(n))),
      work: work.length > 0 ? <span className="mut2">{work.join(" · ")}</span> : null,
      replication: behind ? <span className={i.replication?.linkUp ? "mut2" : "t-crit"}>{behind}</span> : null,
      disk: i.disk && (i.disk.pct === null ? <span className="num">{fill(c.diskFree, { n: formatBytes(i.disk.availableBytes, 1) })}</span> : <MeterValue value={i.disk.pct}>{fill(c.diskFree, { n: formatBytes(i.disk.availableBytes, 1) })}</MeterValue>),
    };
  };
  const rows = x.instances.map((i) => ({ i, cells: cells(i) }));
  const any = (key: keyof ReturnType<typeof cells>) => rows.some((r) => r.cells[key]);
  const columns: (Column | false)[] = [
    { key: "pod", header: c.cols.pod, width: "minmax(220px,1.6fr)" },
    { key: "state", header: c.cols.state, width: "minmax(110px,1fr)", wrap: true },
    any("memory") && { key: "memory", header: c.cols.memory, width: "minmax(170px,1.1fr)" },
    any("connections") && { key: "connections", header: c.cols.connections, width: "minmax(160px,1fr)" },
    any("work") && { key: "work", header: c.cols.work, width: "minmax(190px,1.8fr)", wrap: true },
    any("replication") && { key: "replication", header: c.cols.replication, width: "minmax(110px,.8fr)", wrap: true },
    any("disk") && { key: "disk", header: c.cols.disk, width: "minmax(140px,1fr)" },
  ];
  return (
    <Card title={c.title} className="c12">
      <StaleMark signal="metrics">
        <Table
          label={c.title}
          columns={columns.filter((k): k is Column => k !== false)}
          rows={rows.map(({ i, cells: shown }) => ({
            key: `${i.pod}/${i.role}`,
            href: paths.resources("pod", { namespace: x.namespace, name: i.pod }),
            note: i.queries && i.queries.errors.length > 0
              ? fill(c.errors, { list: i.queries.errors.map((e) => fill(c.errorOf, { class: e.class, n: grouped(Math.round(e.count)) })).join(t.ui.join.list) })
              : undefined,
            cells: shown,
          }))}
        />
      </StaleMark>
    </Card>
  );
}
