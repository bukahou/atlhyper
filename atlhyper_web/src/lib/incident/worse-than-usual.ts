/**
 * 「比平时差」的几个数写成一句（纯函数：数与从什么时候起都是后端给的，这里只填文案）
 */
import type { WorseCopy } from "@/types/i18n-incident";
import type { NewUsualTranslations } from "@/i18n/locales/new-usual";
import type { IncidentNewUsual, WorseThanUsual } from "@/types/incident-view";
import { msText } from "@/lib/format/number";
import { shareText } from "@/lib/incident/what";
import { fill } from "@/lib/format/template";

/** 一个数：毫秒带单位（长的写成秒），其余只写数 */
function amount(unit: WorseThanUsual["unit"], v: number, msUnits: { ms: string; s: string }): string {
  return unit === "ms" ? msText(v, msUnits) : String(Number(v.toFixed(v < 1 ? 2 : v < 10 ? 1 : 0)));
}

/** 说的只是一个接口时是哪一个；说的是整个服务为 null */
export const aloneOf = (u: WorseThanUsual) => (u.onlyOperation && u.operation ? u.operation : null);

/** 只说现在多少：「P95 480 毫秒」；说的只是一个接口时写明是哪个接口、占请求的百分之几 */
export function levelText(u: WorseThanUsual, copy: WorseCopy, msUnits: { ms: string; s: string }): string {
  const level = fill(copy.now[u.unit], { v: amount(u.unit, u.now ?? 0, msUnits) });
  const op = aloneOf(u);
  return op ? fill(copy.onlyOperation, { name: op.name, share: shareText(op.sharePercent), what: level }) : level;
}

/** 「就当新的平时」一栏那一句：按后端给的状态选说法 */
export function newUsualText(
  v: IncidentNewUsual,
  copy: NewUsualTranslations,
  x: { time: (iso: string) => string; levels: string; names: string; lasting: string },
): string {
  const at = v.acceptedAt ? x.time(v.acceptedAt) : "";
  switch (v.status) {
    case "waiting":
      return fill(copy.waiting, { at: v.availableAt ? x.time(v.availableAt) : "" });
    case "available":
      return fill(copy.available, { d: x.lasting, levels: x.levels });
    case "blocked":
      return fill(copy.blocked, { names: x.names });
    case "accepted":
      return fill(copy.accepted, { who: v.acceptedBy || copy.someone, at, levels: x.levels, until: v.until ? x.time(v.until) : "" });
    default: {
      const why = v.items.find((i) => i.endReason === "undone") ?? v.items.at(-1);
      const ended = fill(copy.ended[why?.endReason ?? ""] ?? "", { who: v.undoneBy || copy.someone, at: v.endedAt ? x.time(v.endedAt) : "" });
      return fill(copy.was, { who: v.acceptedBy || copy.someone, at, levels: x.levels }) + ended;
    }
  }
}

export function worseText(u: WorseThanUsual, copy: WorseCopy, msUnits: { ms: string; s: string }, since: string): string {
  if (u.now === null) return fill(copy.notYet, { since });
  const usually: string[] = [];
  const suffix = u.unit === "percent" ? "%" : "";
  if (u.sameTime !== null) {
    usually.push(fill(u.unit === "per_minute" ? copy.low : copy.high, { days: u.days, v: amount(u.unit, u.sameTime, msUnits) + suffix }));
  }
  if (u.earlier !== null) usually.push(fill(copy.earlier, { v: amount(u.unit, u.earlier, msUnits) + suffix }));
  if (u.accepted != null) usually.splice(0, usually.length, fill(copy.accepted, { v: amount(u.unit, u.accepted, msUnits) + suffix }));
  return fill(copy.sentence, { now: levelText(u, copy, msUnits), usual: usually.join(copy.sep), since });
}

/** 主要是哪个接口比它自己平时差；后端说不出是哪一个时为空串。只有一个接口慢的，前一句说的就是它，这里说整个服务看不出来 */
export function worseOperationText(u: WorseThanUsual, copy: WorseCopy, msUnits: { ms: string; s: string }): string {
  const op = u.operation;
  if (!op) return "";
  if (aloneOf(u)) return copy.wholeServiceFine;
  const suffix = u.unit === "percent" ? "%" : "";
  const share = shareText(op.sharePercent);
  const now = amount(u.unit, op.now, msUnits) + suffix;
  if (op.usual === null && op.seldom) return fill(copy.operationSeldom, { name: op.name, share, now, times: op.seldom });
  if (op.usual === null) return fill(copy.operationNew, { name: op.name, share, now });
  return fill(copy.operation, { name: op.name, share, now, usual: amount(u.unit, op.usual, msUnits) + suffix });
}
