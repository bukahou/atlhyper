/**
 * 「比平时差」的几个数写成一句（纯函数：数与从什么时候起都是后端给的，这里只填文案）
 */
import type { WorseCopy } from "@/types/i18n-incident";
import type { WorseThanUsual } from "@/types/incident-view";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";

/** 一个数：毫秒带单位（长的写成秒），其余只写数 */
function amount(unit: WorseThanUsual["unit"], v: number, msUnits: { ms: string; s: string }): string {
  return unit === "ms" ? msText(v, msUnits) : String(Number(v.toFixed(v < 1 ? 2 : v < 10 ? 1 : 0)));
}

export function worseText(u: WorseThanUsual, copy: WorseCopy, msUnits: { ms: string; s: string }, since: string): string {
  if (u.now === null) return fill(copy.notYet, { since });
  const usually: string[] = [];
  const suffix = u.unit === "percent" ? "%" : "";
  if (u.sameTime !== null) {
    usually.push(fill(u.unit === "per_minute" ? copy.low : copy.high, { days: u.days, v: amount(u.unit, u.sameTime, msUnits) + suffix }));
  }
  if (u.earlier !== null) usually.push(fill(copy.earlier, { v: amount(u.unit, u.earlier, msUnits) + suffix }));
  return fill(copy.sentence, { now: fill(copy.now[u.unit], { v: amount(u.unit, u.now, msUnits) }), usual: usually.join(copy.sep), since });
}
