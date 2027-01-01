"use client";

/**
 * 一套一行：是什么、怎样、最要紧的一个读数、谁在用、用多少。有事的在前（后端排）；点一行进那一套。
 * 认得出的与只从链路里看得到的用同一张表，一样都没有的列不画：都没有自己的数时没有「用量」，没有人用时没有「每秒」
 */
import type { MiddlewareSystem } from "@/api/middleware";
import { useI18n } from "@/i18n/context";
import { msText, percentText, rpsText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { MiniArc } from "@/ui/infra/MiniGauge";
import { paths } from "@/lib/paths";
import type { Tone } from "@/types/tone";
import { Dot, Tag } from "@/ui/primitives/basic";
import { Table, type Column } from "@/ui/primitives/table";
import { SystemName } from "./SystemName";
import { mainText, statusText } from "./texts";
import { UsedBy } from "./UsedBy";

export const toneOf = (tone: string): Tone => (tone === "warn" || tone === "crit" || tone === "ok" ? tone : "");

/** 一套的事先写几样，其余点进去看 */
const SHOWN = 3;

export function SystemsTable({ systems, label }: { systems: MiddlewareSystem[]; label: string }) {
  const { t } = useI18n();
  const s = t.ui.middleware;
  const units = t.ui.services.units;
  const has = (of: (x: MiddlewareSystem) => unknown) => systems.some((x) => Boolean(of(x)));
  const traced = systems.every((x) => x.tracesOnly !== null);
  const columns: (Column | false)[] = [
    { key: "name", header: s.cols.name, width: "minmax(210px,1.5fr)" },
    !traced && { key: "state", header: s.cols.state, width: "minmax(190px,1.6fr)", wrap: true },
    traced && has((x) => x.tracesOnly?.address) && { key: "why", header: s.cols.why, width: "minmax(190px,1.6fr)", wrap: true },
    has((x) => x.main) && { key: "main", header: s.cols.main, width: "minmax(150px,1fr)" },
    has((x) => x.usersKnown) && { key: "users", header: s.cols.users, width: "minmax(170px,1.4fr)", wrap: true },
    has((x) => x.load) && { key: "rate", header: s.cols.rate, width: "minmax(96px,auto)", align: "right" },
    has((x) => x.load) && { key: "slowest", header: s.cols.slowest, width: "minmax(96px,auto)", align: "right" },
  ];
  return (
    <Table
      label={label}
      columns={columns.filter((c): c is Column => c !== false)}
      rows={systems.map((x) => ({
        key: x.id,
        href: paths.middleware(x.id),
        cells: {
          name: <span className="nm">{!x.tracesOnly && <Dot tone={toneOf(x.status.tone)} />}<SystemName s={x} /></span>,
          state: <State s={x} />,
          why: x.tracesOnly && <span className="mut2">{s.traces.why[x.tracesOnly.why]}</span>,
          main: x.main && <Main s={x} />,
          users: x.usersKnown ? <UsedBy users={x.users} /> : <span className="mut2">{s.usersUnknown}</span>,
          rate: x.load && (
            <span className="num">
              {rpsText(x.load.perSecond, units.perSec)}
              {x.load.errorPct > 0 && <small className="t-crit"> {fill(s.failing, { pct: percentText(x.load.errorPct) })}</small>}
            </span>
          ),
          slowest: x.load && <span className="num">{msText(x.load.slowestP95Ms, units)}</span>,
        },
      }))}
    />
  );
}

/** 有事的一样一个标签（几个实例都这样的只写一次），没有数的写为什么 */
function State({ s: x }: { s: MiddlewareSystem }) {
  const { t } = useI18n();
  const s = t.ui.middleware;
  if (x.findings.length === 0) {
    const though = x.main?.note === "evicts_full" ? s.gauges.notes.evicts_full : ""; // 旁边写着 100%，说清为什么是正常
    return <span className={x.status.tone === "ok" ? "mut2" : undefined}>{[statusText(x.status.code, s), though].filter(Boolean).join(t.ui.join.clause)}</span>;
  }
  const said = x.findings.filter((f, i) => x.findings.findIndex((o) => o.code === f.code) === i);
  return (
    <span className="fl-t">
      {said.slice(0, SHOWN).map((f) => <Tag key={f.code} tone={toneOf(f.tone)}>{statusText(f.code, s)}</Tag>)}
      {said.length > SHOWN && <small>{fill(t.ui.infra.nodes.more, { n: said.length - SHOWN })}</small>}
    </span>
  );
}

function Main({ s: x }: { s: MiddlewareSystem }) {
  const { t } = useI18n();
  if (!x.main) return null;
  const said = mainText(x.main, t.ui.middleware, t.ui.services.units);
  return (
    <MiniArc fill={x.main.fill} tone={x.main.tone}>
      <em>{said.figure}</em>
      <small>{said.note}</small>
    </MiniArc>
  );
}
