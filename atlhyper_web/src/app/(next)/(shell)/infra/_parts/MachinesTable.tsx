"use client";

/**
 * 节点页那张表：K8s 节点与不在 K8s 里的机器一起，有事的在前（后端排）。每台三个小圆弧（CPU、内存、最满的盘）、温度、上面跑着什么、有没有事；
 * 点一行进那一台。加一台、收外面机器的那一路通不通也在这里。
 */
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { machineRowsQuery } from "@/queries/infra";
import { machinesQuery } from "@/queries/machines";
import { fill } from "@/lib/format/template";
import { useNow } from "@/ui/hooks/useNow";
import type { GaugeKey } from "@/ui/infra/gauge-text";
import { MiniGauge } from "@/ui/infra/MiniGauge";
import { rowCalm, rowTroubles, type MachineRow } from "@/ui/infra/row-text";
import { AddMachine } from "@/ui/machines/AddMachine";
import { paths } from "@/lib/paths";
import type { Tone } from "@/types/tone";
import { Btn, Dot, Tag } from "@/ui/primitives/basic";
import { Card, Note } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LockedAction } from "@/ui/states/Locked";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { useNoTelemetry } from "@/ui/states/NoTelemetry";
import { QueryBlock } from "@/ui/states/QueryBlock";

/** 一台的事先写几样，其余点进去看 */
const SHOWN = 3;
const toneOf = (tone: string): Tone => (tone === "warn" || tone === "crit" || tone === "ok" ? tone : "");

export function MachinesTable({ clusterId, unheard }: { clusterId: string; unheard: boolean }) {
  const { t } = useI18n();
  const s = t.ui.infra.nodes;
  const m = t.ui.machines;
  const now = useNow();
  const query = useQuery(machineRowsQuery(clusterId));
  const outside = useQuery(machinesQuery(clusterId));
  const list = outside.data;
  const noTelemetry = useNoTelemetry();
  const canAdd = useCan()("clusters.manage");
  const [adding, setAdding] = useState(false);
  const d = query.data;
  const gauge = (r: MachineRow, key: GaugeKey) => {
    const g = r.gauges.items.find((x) => x.key === key);
    if (g) return <MiniGauge g={g} />;
    const pending = r.gauges.absent.some((a) => a.key === key && a.reason === "pending");
    return <span className="mut2">{pending ? s.notYet : s.noReading}</span>;
  };
  const running = (r: MachineRow) => {
    if (!r.outside) return r.pods === null ? s.noReading : fill(s.pods, { n: r.pods });
    const what = [r.scripts?.own ? fill(s.scripts, { n: r.scripts.own }) : "", r.containers?.running ? fill(s.containers, { n: r.containers.running }) : ""].filter(Boolean);
    return what.length > 0 ? what.join(" · ") : s.noReading;
  };
  const trouble = (r: MachineRow) => {
    const all = rowTroubles(r, now, t);
    if (all.length === 0) return <span className="mut2">{rowCalm(r, t)}</span>;
    return (
      <span className="fl-t">
        {all.slice(0, SHOWN).map((x) => <Tag key={x.text} tone={x.tone}>{x.text}</Tag>)}
        {all.length > SHOWN && <small>{fill(s.more, { n: all.length - SHOWN })}</small>}
      </span>
    );
  };
  return (
    <Card
      title={s.title}
      className="c12 fleet"
      aside={
        <span className="row wrap">
          {d && d.rows.length > 0 && <span title={d.hardwareChecks > 0 ? fill(s.checks, { checks: d.hardwareChecks }) : undefined}>{fill(d.troubled > 0 ? s.someTroubled : s.allFine, { n: d.rows.length, bad: d.troubled })}</span>}
          {canAdd ? <Btn small icon="plus" onClick={() => setAdding(true)} disabled={clusterId === ""}>{m.add}</Btn> : <LockedAction need="clusters.manage">{m.add}</LockedAction>}
        </span>
      }
    >
      <QueryBlock signal="metrics" query={query} requireCluster isEmpty={(x) => x.rows.length === 0 && !x.nodesMissing} empty={unheard ? s.emptyUnheard : s.empty}>
        {(x) => (
          <>
            {x.nodesMissing && <p className="g-li"><LoadFailed query={query} line what={s.missing} /></p>}
            {unheard && x.rows.length > 0 && <div className="card-bd"><Note tone="warn">{s.emptyUnheard}</Note></div>}
            {list && list.intake !== "ready" && list.machines.length > 0 && <div className="card-bd"><Note tone="warn">{m.intake[list.intake]}</Note></div>}
            {x.rows.length > 0 && (
              <Table
                ownPhone
                label={s.title}
                columns={[
                  { key: "machine", header: s.cols.machine, width: "minmax(170px,1.4fr)" },
                  { key: "cpu", header: "CPU", width: "minmax(84px,.6fr)" },
                  { key: "memory", header: t.ui.infra.node.gauges.names.memory, width: "minmax(84px,.6fr)" },
                  { key: "disk", header: t.ui.infra.node.gauges.names.disk, width: "minmax(130px,.9fr)" },
                  { key: "temp", header: s.cols.temp, width: "72px", align: "right" },
                  { key: "running", header: s.cols.running, width: "minmax(130px,1fr)", wrap: true },
                  { key: "trouble", header: s.cols.trouble, width: "minmax(210px,2fr)", wrap: true },
                ]}
                rows={x.rows.map((r) => ({
                  key: `${r.outside}/${r.name}`,
                  href: r.outside ? paths.machine(r.name) : paths.node(r.name),
                  cells: {
                    machine: <span className="nm"><Dot tone={toneOf(r.tone)} /><b>{r.name}</b><small>{r.outside ? s.outside : (s.roles[r.role] ?? "")}</small></span>,
                    cpu: gauge(r, "cpu"),
                    memory: gauge(r, "memory"),
                    disk: gauge(r, "disk"),
                    temp: r.tempC === null ? <span className="mut2">{s.noReading}</span> : <span className="num">{Math.round(r.tempC)} °C</span>,
                    running: <span className="mut2">{running(r)}</span>,
                    trouble: trouble(r),
                  },
                }))}
              />
            )}
            {outside.isError && <p className="g-li"><LoadFailed query={outside} line what={s.outside} /></p>}
            {noTelemetry && <p className="card-bd sm mut2">{[t.ui.infra.node.gauges.names.disk, s.cols.temp].join(t.ui.join.list) + t.ui.join.colon + t.ui.states.noTelemetryShort}</p>}
            {list && list.machines.length === 0 && <p className="card-bd sm mut2">{list.intake === "ready" ? m.empty : m.intake[list.intake]}</p>}
          </>
        )}
      </QueryBlock>
      {adding && <AddMachine clusterId={clusterId} onClose={() => setAdding(false)} />}
    </Card>
  );
}
