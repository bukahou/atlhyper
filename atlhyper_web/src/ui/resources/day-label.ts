/** 「今天 02-01 周一」「01-31 周日」：date 是后端按看的人的时区分好的 YYYY-MM-DD；不是今年的带上年份 */
import type { Language } from "@/types/common";

interface Copy {
  today: string;
  yesterday: string;
}

/** 那一天的正午：换算成哪个时区都不会跨天 */
const noon = (date: string) => new Date(`${date}T12:00:00`);

export function dayLabel(date: string, now: Date, copy: Copy, language: Language): string {
  const at = noon(date);
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 12);
  const back = Math.round((today.getTime() - at.getTime()) / 86_400_000);
  const day = at.getFullYear() === now.getFullYear() ? date.slice(5) : date;
  const lead = back === 0 ? copy.today : back === 1 ? copy.yesterday : "";
  return [lead, day, new Intl.DateTimeFormat(language, { weekday: "short" }).format(at)].filter(Boolean).join(" ");
}
