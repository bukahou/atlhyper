/** 仪表上的字：多少、标题右边一句、下面一句。比平时高没高、算不算事都由后端判，这里只填模板 */
import type { components } from "@/types/api.gen";
import type { UiTranslations } from "@/types/i18n-ui";
import { formatBytes } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { bitsRate, bytesRate, celsius, figureText, percent, type Figure } from "./units";

export type NodeGauges = components["schemas"]["NodeGauges"];
export type NodeGauge = components["schemas"]["NodeGauge"];
export type GaugeKey = NodeGauge["key"];
type Copy = UiTranslations["infra"]["node"]["gauges"];

const FORMAT: Record<GaugeKey, (v: number) => Figure> = { cpu: percent, memory: percent, disk: percent, temp: celsius, diskIO: bytesRate, network: bitsRate };

export const gaugeFigure = (g: NodeGauge): Figure => FORMAT[g.key](g.value);

/** 标题右边：一共多少；不知道的为空串 */
export function gaugeSize(g: NodeGauge, s: Copy): string {
  if (g.key === "disk") return g.mount;
  if (g.of <= 0) return "";
  if (g.key === "cpu") return fill(s.cores, { cores: g.of });
  if (g.key === "memory") return formatBytes(g.of, 0);
  return g.key === "network" ? figureText(bitsRate(g.of)) : "";
}

/** 占几成：有在用、不到 1% 的不写成 0 */
const few = (pct: number) => (pct > 0 && pct < 1 ? "<1" : Math.round(pct));

/** 下面那几句：与平时比，再是还剩多少、占几成 */
export function gaugeLines(g: NodeGauge, s: Copy): string[] {
  const usual = g.usual ? fill(s.usual[g.usual.against], { delta: Math.max(Math.round(Math.abs(g.usual.delta)), 1), value: Math.round(g.usual.value), n: g.usual.samples, of: g.usual.learnAfter }) : "";
  const fact: Record<GaugeKey, string> = {
    cpu: "",
    memory: g.free > 0 ? fill(s.free, { size: formatBytes(g.free, 1) }) : "",
    disk: g.free > 0 ? fill(s.free, { size: formatBytes(g.free, g.free >= 2 ** 40 ? 1 : 0) }) : "",
    diskIO: g.fill === null ? "" : fill(s.busy, { pct: few(g.fill) }),
    network: g.fill === null ? "" : fill(s.link, { pct: few(g.fill) }),
    temp: g.of > 0 ? fill(s.critical, { at: Math.round(g.of) }) : "",
  };
  return [usual, fact[g.key]].filter(Boolean);
}

/** 取不到的收成一行：刚接上的一起说，其余一样一句 */
export function absentLines(absent: NodeGauges["absent"], s: Copy, join: string): string[] {
  const names = (reason: string) => absent.filter((a) => a.reason === reason).map((a) => s.names[a.key]).join(join);
  return (["pending", "unavailable", "lvm_volume", "root_device"] as const).flatMap((reason) => (names(reason) ? [fill(s.absent[reason], { what: names(reason) })] : []));
}
