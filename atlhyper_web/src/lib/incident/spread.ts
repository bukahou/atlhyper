/**
 * 「怎么传开的」一行的字（纯函数）：画的是什么、最高多少、平时多少或比源头晚多久。数都由后端给
 */
import { objectName } from "@/lib/incident/object-name";
import type { IncidentChain } from "@/api/aiops";
import type { components } from "@/types/api.gen";
import type { glanceZh } from "@/i18n/locales/ui-glance-zh";
import { formatBytes } from "@/lib/format";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { clockText, shortDateTime } from "@/ui/format/time";
import { delayLabel } from "@/ui/incidents/format";

export type SpreadRow = components["schemas"]["SpreadRow"];
type Copy = (typeof glanceZh)["spread"];

interface Texts {
  copy: Copy;
  metrics: Record<string, string>;
  types: Record<string, string>;
  units: { ms: string; s: string };
  delay: { s: string; ms: string; m: string; h: string; hOnly: string };
}

export function numberText(v: number, unit: string, units: { ms: string; s: string }): string {
  if (unit === "ms") return msText(v, units);
  if (unit === "bytes") return formatBytes(v, 0);
  if (unit === "percent") return `${Number(v.toFixed(v < 1 ? 2 : v < 10 ? 1 : 0))}%`;
  return String(Number(v.toFixed(1)));
}

/** 这一行是谁；没有权限看主机名的，写它是哪一种 */
export const rowName = (row: Pick<SpreadRow, "name" | "type">, types: Record<string, string>): string => objectName(row.type, row.name, { clusterLogs: "" }) || (types[row.type] ?? row.type);

export function rowLines(row: SpreadRow, now: Date, t: Texts): { sub: string; value: string; note: string } {
  const c = t.copy;
  const late = row.lateSeconds;
  const when = late === null ? "" : late === 0 ? c.same : fill(late > 0 ? c.late : c.early, { d: delayLabel(Math.abs(late), t.delay) });
  if (row.shape === "curve" && row.metric) {
    const n = (v: number) => numberText(v, row.metric!.unit, t.units);
    const usual = row.usual === null ? "" : fill(c.usual, { v: n(row.usual) });
    return { sub: t.metrics[row.metric.key] ?? row.metric.key, value: row.peak === null ? "" : fill(c.peak, { v: n(row.peak) }), note: when || usual };
  }
  const at = (iso: string) => shortDateTime(iso, now).slice(-5);
  const span = row.to ? fill(c.band, { from: at(row.from), to: at(row.to) }) : fill(c.bandLive, { from: at(row.from) });
  if (row.replicas?.down === 0) return { sub: fill(row.replicas.newVersionDown ? c.newVersion : c.replicasIntact, { n: row.replicas.desired }), value: span, note: when };
  if (row.replicas) return { sub: fill(c.replicas, { n: row.replicas.desired }), value: `${row.replicas.desired - row.replicas.down} / ${row.replicas.desired}`, note: when || span };
  if (row.type === "external") return { sub: row.failures > 0 ? fill(c.failures, { n: row.failures }) : c.unreachable, value: span, note: when };
  if (row.peakErrorPct !== null) return { sub: t.metrics["call.error_rate"] ?? "", value: fill(c.peak, { v: numberText(row.peakErrorPct, "percent", t.units) }), note: when || span };
  return { sub: row.name ? rowName({ name: "", type: row.type }, t.types) : "", value: span, note: when };
}

/** 时间轴里的几个时刻；在时间轴之前的发布另写一行 */
export function marksOnAxis(chain: Pick<IncidentChain, "spread" | "window">, copy: Record<string, string>): { at: string; text: string; release: boolean }[] {
  return chain.spread.marks
    .filter((m) => m.at >= chain.window.from && m.at <= chain.window.to)
    .map((m) => ({ at: m.at, text: fill(copy[m.kind] ?? "{at}", { at: clockText(Date.parse(m.at), false) }), release: m.kind === "release" }));
}
