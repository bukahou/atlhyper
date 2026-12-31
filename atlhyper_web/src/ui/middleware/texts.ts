/** 中间件页上的字：状态、仪表、各实例在忙什么（纯函数）。好坏、占几成、先后都由后端给，这里只填模板 */
import type { MiddlewareFinding, MiddlewareGauge, MiddlewareInstance, MiddlewareSystem, MiddlewareTracesOnly } from "@/api/middleware";
import { formatBytes } from "@/lib/format";
import { middlewareNote } from "@/lib/incident/script-text";
import type { UiTranslations } from "@/types/i18n-ui";
import { grouped, msText, percentText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import type { Figure } from "@/ui/infra/units";

export type MiddlewareCopy = UiTranslations["middleware"];
type Units = UiTranslations["services"]["units"];

export const statusText = (code: string, copy: MiddlewareCopy): string => copy.status[code] ?? copy.status.unknown;

/** 命名空间/名字，kubectl 里找得到的写法；只从链路里看到的没有名字，写应用连的地址，没有地址写在哪 */
export function systemName(s: Pick<MiddlewareSystem, "namespace" | "name"> & { tracesOnly?: MiddlewareTracesOnly | null }, copy: MiddlewareCopy): string {
  if (s.tracesOnly) return s.tracesOnly.address || (copy.traces.why[s.tracesOnly.why] ?? "");
  return s.namespace ? `${s.namespace}/${s.name}` : s.name;
}

/** 每秒几次、几条：不到 10 的留一位小数，有在用的不写成 0 */
export const perSecond = (n: number): string => (n < 10 ? percentText(n) : grouped(Math.round(n)));

const cut = (text: string): Figure => {
  const at = text.lastIndexOf(" ");
  return at < 0 ? { num: text, unit: "" } : { num: text.slice(0, at), unit: text.slice(at + 1) };
};

export const isBytes = (key: string): boolean => ["memory", "storage", "size", "buffer"].includes(key);

/** 一条曲线、一个仪表的数怎么写 */
export function amountText(key: string, v: number, units: Units): string {
  if (isBytes(key)) return formatBytes(v, 1);
  if (key === "hitPct" || key === "failedPct") return `${percentText(v)}%`;
  if (key === "avgMs") return msText(v, units);
  return perSecond(v);
}

/** 仪表里的大字：说得出占几成的写几成，否则写是多少 */
export function gaugeFigure(g: MiddlewareGauge, units: Units): Figure {
  if (g.fill !== null) return { num: g.fill > 0 && g.fill < 1 ? "<1" : String(Math.round(g.fill)), unit: "%" };
  return cut(amountText(g.key, g.value, units));
}

/** 仪表下面那几句：是多少、上限多少、哪个实例的、满了会怎样 */
export function gaugeLines(g: MiddlewareGauge, copy: MiddlewareCopy, units: Units): string[] {
  const c = copy.gauges;
  const value = g.key === "hitPct" || g.fill === null ? "" : amountText(g.key, g.value, units);
  const limit = g.limit === null ? (g.key === "hitPct" || g.key === "size" ? "" : c.noLimit) : fill(g.key === "storage" ? c.capacity : c.of, { n: amountText(g.key, g.limit, units) });
  return [[value, limit].filter(Boolean).join(" · "), g.pod, c.notes[g.note] ?? ""].filter(Boolean);
}

/** 清单上那一个数：小圆弧旁边写的 */
export function mainText(g: MiddlewareGauge, copy: MiddlewareCopy, units: Units): { figure: string; note: string } {
  const amount = amountText(g.key, g.value, units);
  const name = copy.gauges.names[g.key] ?? g.key;
  return g.fill === null || g.key === "hitPct" ? { figure: amount, note: name } : { figure: `${Math.round(g.fill)}%`, note: `${name} ${amount}` };
}

/** 一样不对说清楚：哪个实例、多少。连不上、没有在跑的没有数，说可能是怎么回事（事件里那句「原来连得上」这里说不准） */
export function findingNote(f: MiddlewareFinding, copy: MiddlewareCopy, said: UiTranslations["what"]["middleware"]): string {
  if (f.code === "unreachable" || f.code === "not_running") return [f.pod, copy.statusMore[f.code]].filter(Boolean).join(" · ");
  return middlewareNote(f, said);
}

/** 一个实例在忙什么 */
export function workText(i: MiddlewareInstance, copy: MiddlewareCopy, units: Units): string[] {
  const c = copy.instances;
  const say = (v: number | null | undefined, text: (v: number) => string) => (v === null || v === undefined ? "" : text(v));
  return [
    say(i.redis?.commandsPerSecond, (n) => fill(c.commands, { n: perSecond(n) })),
    say(i.redis?.hitPct, (pct) => fill(c.hit, { pct: percentText(pct) })),
    say(i.redis?.evictedPerMinute, (n) => (n > 0 ? fill(c.evicted, { n: perSecond(n) }) : "")),
    say(i.queries?.perSecond, (n) => fill(c.queries, { n: perSecond(n) })),
    say(i.queries?.avgMs, (n) => fill(c.avg, { ms: msText(n, units) })),
    say(i.queries?.failedPct, (pct) => (pct > 0 ? fill(c.failed, { pct: percentText(pct) }) : "")),
    say(i.database?.commitsPerSecond, (n) => fill(c.commits, { n: perSecond(n) })),
    say(i.database?.rollbacksPerSecond, (n) => (n > 0 ? fill(c.rollbacks, { n: perSecond(n) }) : "")),
    say(i.database?.hitPct, (pct) => fill(c.hit, { pct: percentText(pct) })),
    say(i.database?.deadlocks, (n) => (n > 0 ? fill(c.deadlocks, { n: grouped(Math.round(n)) }) : "")),
    say(i.database?.queriesPerSecond, (n) => fill(c.queries, { n: perSecond(n) })),
    say(i.database?.slowPerMinute, (n) => (n > 0 ? fill(c.slow, { n: perSecond(n) }) : "")),
  ].filter(Boolean);
}

/** 从的离主多远；主、不分主从的为空串 */
export function replicationText(i: MiddlewareInstance, copy: MiddlewareCopy): string {
  const r = i.replication;
  if (!r) return "";
  if (!r.linkUp) return copy.instances.linkDown;
  if (r.lagSeconds) return fill(copy.instances.lagSeconds, { n: grouped(r.lagSeconds) });
  return r.lagBytes ? fill(copy.instances.lag, { n: formatBytes(r.lagBytes, 0) }) : copy.instances.inStep;
}

/** 是不是主；不分主从、没有问到为 null */
export const isPrimary = (i: MiddlewareInstance): boolean | null => i.redis?.primary ?? i.database?.primary ?? null;

/** 角色后面写主、从；没有问到不写 */
export function primaryText(i: MiddlewareInstance, copy: MiddlewareCopy): string {
  const primary = isPrimary(i);
  return primary === null ? "" : primary ? copy.instances.primary : copy.instances.replica;
}
