/** 盘的健康怎么写：好不好、还能用几天、读不到的是为什么都由后端给，这里只填模板 */
import { hardwareItem } from "@/lib/incident/script-text";
import type { components } from "@/types/api.gen";
import type { Translations } from "@/types/i18n";
import { fill } from "@/lib/format/template";

type Schemas = components["schemas"];
export type HostHealth = Schemas["HostHealth"];
export type DiskHealth = Schemas["DiskHealth"];
type Finding = Schemas["HealthFinding"];

const YEAR = 365;

/** 约几天写成人看的：三个月以内写天，两年以内写月，再远写年，5 年以上不细说 */
export function lifeSpan(days: number, s: Translations["ui"]["infra"]["node"]["health"]): string {
  if (days >= 5 * YEAR) return s.span.years5;
  if (days >= 2 * YEAR) return fill(s.span.years, { n: Math.round((days / YEAR) * 10) / 10 });
  if (days > 90) return fill(s.span.months, { n: Math.round(days / 30) });
  return fill(s.span.days, { n: Math.max(1, Math.round(days)) });
}

export function wearText(wear: DiskHealth["wear"], s: Translations["ui"]["infra"]["node"]["health"]): string {
  return fill(s.wear[wear.state] ?? s.unknown, { time: wear.days === null ? "" : lifeSpan(wear.days, s) });
}

/** 一样不对：怎样了、多少、该做什么；第一次看见时就这样的写明 */
export function findingText(f: Finding, t: Translations): string {
  const said = t.ui.what.hardware;
  const s = t.ui.infra.node.health;
  if (f.code === "sectors_bad") return fill(s.sectorsBad, { n: f.value ?? "?" });
  const whole = (v: number | null) => (v === null ? "?" : v.toFixed(0));
  const note = fill(said.notes[f.code] ?? "", { n: whole(f.value), from: whole(f.from) });
  return [said.problems[f.code], note, said.todo[f.code], f.known ? s.known : ""].filter(Boolean).join(t.ui.join.comma);
}

/** 清单、首页点名写的一句：是哪一样东西、怎样了，另外还有几样 */
export function healthNoteText(note: Schemas["HealthNote"], t: Translations): string {
  const said = t.ui.what.hardware;
  return `${hardwareItem(note.part, note.name, said)} ${said.problems[note.finding.code] ?? ""}${note.more > 0 ? fill(t.ui.infra.node.health.more, { n: note.more }) : ""}`;
}
