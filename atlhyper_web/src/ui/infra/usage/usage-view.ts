/** 谁在用 → 页面上画什么（纯函数）：指着的那一刻是第几格、那一格的排行、每一行叫什么。谁先谁后、各是多少都由后端给 */
import type { MachinePrograms, ProgramsSpan } from "@/api/machines";
import { formatBytes } from "@/lib/format";
import type { Translations } from "@/types/i18n";
import type { AreaLayer } from "@/ui/charts/AreaChart";
import { fill } from "@/ui/format/template";
import type { UiRange } from "@/ui/hooks/useUiRange";
import { bytesRate, figureText } from "../units";

export type UsageList = MachinePrograms["lists"][number];
export type UsageRow = UsageList["rows"][number];
export type UsageResource = UsageList["resource"];
type Texts = Translations["ui"]["whoUses"];

/** 与上面几张图看同一段：固定的几档是最近几小时，自己选的一段写明起止 */
export const programsSpan = (range: UiRange, hours: number): ProgramsSpan => (range.kind === "custom" ? { start: range.from, end: range.to } : { hours });

/** 看哪里：某一格；整段的平均；指着的那一刻没有数 */
export type Spot = number | "whole" | "none";

/** 指着的那一刻落在第几格；隔得比两格还远是那一刻没有数 */
export function spotAt(list: UsageList, at: number): Spot {
  const times = list.times.map((x) => Date.parse(x));
  let best = -1;
  times.forEach((x, i) => {
    if (best < 0 || Math.abs(x - at) < Math.abs(times[best] - at)) best = i;
  });
  return best >= 0 && Math.abs(times[best] - at) <= list.stepSeconds * 2000 ? best : "none";
}

export interface RankLine {
  row: UsageRow;
  value: number;
}

/** 那一格的排行；「其他」单独放，它一直在最后 */
export function ranking(list: UsageList, spot: Spot): { lines: RankLine[]; other: RankLine | null } {
  const all =
    spot === "none" ? [] : spot === "whole" ? list.rows.map((row) => ({ row, value: row.value })) : (list.order[spot] ?? []).map((i) => ({ row: list.rows[i], value: list.rows[i].points[spot] }));
  const used = all.filter((x) => x.value > 0);
  return { lines: used.filter((x) => x.row.kind !== "other"), other: used.find((x) => x.row.kind === "other") ?? null };
}

/** 收得到数的最后一格离这段时间的末尾有多远：差得多时不能叫「现在」 */
export function lastIsNow(list: UsageList, end: string): boolean {
  const last = list.times.at(-1);
  return last !== undefined && Date.parse(end) - Date.parse(last) <= Math.max(list.stepSeconds * 3, 180) * 1000;
}

/** 一行叫什么，后面小字写它是什么、在哪个服务里 */
export function rowName(row: UsageRow, s: Texts): { name: string; note: string } {
  if (row.kind === "pods" || row.kind === "other") return { name: s.named[row.kind], note: "" };
  if (row.name === "") return { name: s.named.session, note: "" };
  return { name: row.name, note: row.inside ? fill(s.inside, { unit: row.inside }) : s.kinds[row.kind] };
}

export function amount(resource: UsageResource, value: number): string {
  if (resource === "cpu") return `${value < 9.95 ? value.toFixed(1) : Math.round(value)}%`;
  if (resource === "memory") return formatBytes(value, value >= 1024 ** 3 ? 1 : 0);
  return figureText(bytesRate(value));
}

/** 叠加图的各层：平均用得最多的在最下面，「其他」在最上面 */
export const stackLayers = (list: UsageList): AreaLayer[] => {
  const times = list.times.map((x) => Date.parse(x));
  return list.rows.map((row, i) => ({ key: String(i), className: `hue${row.color}`, points: times.map((t, at) => ({ t, v: row.points[at] })) }));
};
