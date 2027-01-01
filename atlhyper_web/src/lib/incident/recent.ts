/**
 * 总览「最近出过的事」每条下面那行小字（纯函数）：多久好的、为什么。没查清的只写没查清，还差什么在事件页看
 */
import type { Incident } from "@/api/aiops";
import type { homeZh } from "@/i18n/locales/ui-home-zh";
import type { incidentListZh } from "@/i18n/locales/ui-incident-list-zh";
import { fill } from "@/lib/format/template";
import { isActive } from "@/ui/incidents/format";

interface Texts {
  copy: (typeof homeZh)["recent"];
  list: typeof incidentListZh;
  /** 坏了多久 */
  lasted: string;
  /** 不是正常恢复的（失联关闭、当作新的平时、还在观察）怎么说；正常恢复的为空串 */
  ended: string;
  /** 没有权限看结论 */
  hidden: boolean;
}

export function recentNote(x: Pick<Incident, "state" | "clearing" | "cause">, t: Texts): string {
  const how = t.ended || fill(isActive(x.state) && !x.clearing ? t.copy.live : t.copy.over, { d: t.lasted });
  const cause = x.cause;
  if (!cause) return how;
  const told = !t.hidden && (cause.state === "found" || cause.state === "partial") && cause.statement;
  return [how, told || (t.list.cause.state[cause.state] ?? "")].filter(Boolean).join(" · ");
}
