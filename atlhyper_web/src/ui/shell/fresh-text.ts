/**
 * 顶栏新鲜度弹层里的两句说法：哪些服务的日志可能断了、集群的时钟与主控差多少（判断由后端做；这里只填模板）。
 */
import { fill } from "@/lib/format/template";
import { ago } from "@/lib/format/time";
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

/** 集群的时钟与主控差多少写成一句（差几秒由后端给） */
export function clusterClockText(clock: { behind: boolean; seconds: number }, texts: { clusterClockBehind: string; clusterClockAhead: string }, units: DurationUnits): string {
  return fill(clock.behind ? texts.clusterClockBehind : texts.clusterClockAhead, { gap: durationLabel(clock.seconds, units) });
}
