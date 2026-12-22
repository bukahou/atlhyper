/**
 * 一个时刻在某个时区的钟面上是哪天、星期几、几点（纯函数，换算交给 Intl）。只做显示：时段什么时候开始由后端算
 */
export interface ZonedMoment {
  year: string;
  /** MM-DD */
  date: string;
  /** 0 = 周日 … 6 = 周六 */
  weekday: number;
  /** HH:MM */
  time: string;
}

const WEEKDAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const formats = new Map<string, Intl.DateTimeFormat | null>();

function formatOf(zone: string): Intl.DateTimeFormat | null {
  let format = formats.get(zone);
  if (format === undefined) {
    try {
      format = new Intl.DateTimeFormat("en-US", { timeZone: zone, hourCycle: "h23", weekday: "short", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
    } catch {
      format = null;
    }
    formats.set(zone, format);
  }
  return format;
}

/** 这台设备认不认得这个时区名（后端认得的，旧浏览器不一定认得） */
export const knowsTimeZone = (zone: string): boolean => formatOf(zone) !== null;

/** 时区名认不出时按 UTC；调用方先用 knowsTimeZone 判断 */
export function zonedMoment(at: Date, zone: string): ZonedMoment {
  const format = formatOf(zone) ?? formatOf("UTC");
  const parts = Object.fromEntries((format?.formatToParts(at) ?? []).map((p) => [p.type, p.value]));
  return { year: parts.year, date: `${parts.month}-${parts.day}`, weekday: WEEKDAYS.indexOf(parts.weekday), time: `${parts.hour}:${parts.minute}` };
}

/** 全部时区名，看的人的在最前，其次已经存下的那个与 UTC */
export function allTimeZones(first: string[]): string[] {
  return [...new Set([...first.filter((z) => z !== ""), "UTC", ...Intl.supportedValuesOf("timeZone")])];
}
