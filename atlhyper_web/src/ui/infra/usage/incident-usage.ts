/** 事件开始那会儿谁在用 → 一句话（纯函数）。是谁、各多少、看哪一刻都由后端给 */
import type { IncidentPrograms } from "@/api/aiops";
import type { Translations } from "@/types/i18n";
import { fill } from "@/lib/format/template";
import { amount, rowName } from "./usage-view";

type Usage = IncidentPrograms["items"][number];
type Texts = Translations["ui"]["whoUses"];

export function usageLine(u: Usage, s: Texts, listSep: string): string {
  const c = s.incident;
  if (u.state !== "ok") return fill(c.unknown, { host: u.host, why: whyUnknown(u, s) });
  if (u.total <= 0) return fill(c.idle[u.span], { host: u.host });
  const lead = fill(u.span === "before" ? c.before : c.peak[u.resource], { host: u.host, total: amount(u.resource, u.total) });
  const who = u.programs.map((p) => fill(c.one, { name: rowName(p, s).name, amount: amount(u.resource, p.value) })).join(listSep);
  return lead + (who ? tight(fill(c.mostly, { who })) : c.spread);
}

/** 中文、日文的句子里，名字是西文时两边留空格；是中文、日文时不留 */
const CJK = "\\p{sc=Han}\\p{sc=Hiragana}\\p{sc=Katakana}ー、。，（）";
const loose = new RegExp(`(?<=[${CJK}]) (?=[${CJK}])`, "gu");
const tight = (line: string) => line.replace(loose, "");

function whyUnknown(u: Usage, s: Texts): string {
  switch (u.state) {
    case "ok":
      return "";
    case "failed":
      return s.incident.failed;
    case "not_counted":
      return s.notCounted[u.resource === "cpu" || u.resource === "memory" ? u.resource : "disk"];
    case "agent_old":
      return u.outside ? s.states.agent_old : s.states.agent_old_node;
    default:
      return s.states[u.state];
  }
}
