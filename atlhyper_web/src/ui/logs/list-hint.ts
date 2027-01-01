/**
 * 日志列表上的两处写法（纯函数）：右上角那一句、展开一行后的时间。
 */
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { rowTime } from "@/lib/format/time";

export interface ListHintTexts {
  hint: string;
  latest: string;
  shownUntil: string;
}

/**
 * 实时时不写总数：柱图上已经有，两处各自刷新、查的时刻不同，各写一个会对不上。
 * 停下后（pausedTo：停在什么时候）总数不再变，写出来并说明截到什么时候。
 */
export function listHint({ total, shown, pausedTo }: { total: number; shown: number; pausedTo: string | null }, w: ListHintTexts): string {
  if (total <= shown) return w.hint;
  if (pausedTo === null) return fill(w.latest, { count: grouped(shown) });
  return fill(w.shownUntil, { to: pausedTo, total: grouped(total), count: grouped(shown) });
}

/** 展开一行后的时间：先写设备时区的（与列表同一个时区，总带日期），再写原始的 UTC */
export function rowTimes(iso: string): { local: string; utc: string } {
  return { local: rowTime(iso, true, true), utc: iso };
}

/**
 * 没有看容器日志的权限时的那一句（模板，{n} 几条、{need} 要什么权限）；看得到、或这段时间里一条都没有时为 null。
 * hidden 是后端给的：同样的时间段与筛选下没列出来的有几条，不看关键词
 */
export function containerLogsNote(hidden: number | undefined, searching: boolean, w: { containerHidden: string; containerNotSearched: string }): string | null {
  if (!hidden) return null;
  return searching ? w.containerNotSearched : w.containerHidden;
}
