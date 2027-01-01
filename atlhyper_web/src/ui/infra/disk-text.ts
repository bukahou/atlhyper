/** 一块盘怎么写：要不要注意、大约哪天满都由后端判，这里只填模板 */
import { formatBytes } from "@/lib/format/number";
import type { components } from "@/types/api.gen";
import type { Translations } from "@/types/i18n";
import { fill } from "@/lib/format/template";

export type NodeVolume = components["schemas"]["NodeVolume"];
type DiskText = Translations["ui"]["infra"]["node"]["disks"];

/** 后端给的是照现在的速度外推的，半年以后的只写到哪个月 */
const FAR_DAYS = 180;

export const wholeDays = (days: number) => Math.max(1, Math.round(days));

/** 大约什么时候满 */
export function outlookText(v: NodeVolume, s: DiskText): string {
  const { state, days, fullAt } = v.outlook;
  if (state !== "days" || days === null) return s.outlook[state] ?? "";
  return days > FAR_DAYS ? fill(s.outlook.far, { at: fullAt.slice(0, 7) }) : fill(s.outlook.days, { n: wholeDays(days), at: fullAt.slice(5) });
}

/** 清单、首页点名写的一句：是哪一块、还剩多少、大约几天满 */
export function volumeText(v: NodeVolume, s: DiskText): string {
  const { days } = v.outlook;
  const params = { role: s.roles[v.role] ?? "", mount: v.mount, left: formatBytes(v.availBytes, 1) };
  if (v.role !== "data") return fill(s.named.used, { mount: v.mount, pct: Math.round(v.usagePct) });
  if (days !== null) return fill(s.named.days, { ...params, n: wholeDays(days) });
  return fill(s.named.left, { ...params, pct: Math.round(v.leftPct * 10) / 10 });
}

/** 哪几块占一格：启动分区要注意了才写 */
export const shownVolumes = (list: NodeVolume[]) => list.filter((v) => v.role !== "boot" || v.tone === "warn" || v.tone === "crit");
