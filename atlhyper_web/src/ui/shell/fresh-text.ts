/**
 * 顶栏新鲜度弹层里日志那一项的说法：哪些服务的日志可能断了（判断由后端做，给出服务、最新一条的时刻与平时最长的空档；这里只填模板）。
 */
import { fill } from "@/ui/format/template";
import { ago } from "@/ui/format/time";
import { durationLabel, type DurationUnits } from "@/ui/incidents/format";

export interface SilentServicesTexts {
  silentServices: string;
  silentServiceItem: string;
  silentServiceSep: string;
}

/** 后端给的「日志可能断了的服务」写成一句；没有时为空串 */
export function silentServicesText(
  list: { service: string; lastDataAt: string; usualGapSeconds: number }[] | undefined,
  now: Date,
  texts: SilentServicesTexts,
  agoText: Parameters<typeof ago>[2],
  units: DurationUnits,
): string {
  if (!list || list.length === 0) return "";
  const items = list.map((x) => fill(texts.silentServiceItem, { service: x.service, ago: ago(x.lastDataAt, now, agoText), gap: durationLabel(x.usualGapSeconds, units) }));
  return fill(texts.silentServices, { list: items.join(texts.silentServiceSep) });
}
