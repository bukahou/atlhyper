/**
 * 发布之后有没有变差 → 文字。判了什么、点谁的名、先说哪一句都由后端定，这里只拼文案。
 */
import type { components } from "@/types/api.gen";
import type { releaseAfterZh } from "@/i18n/locales/ui-release-after-zh";
import type { servicesZh } from "@/i18n/locales/ui-services-zh";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";

export type ReleaseAfter = components["schemas"]["ReleaseAfter"];
export type ReleaseOutcome = components["schemas"]["ReleaseOutcome"];
type Texts = typeof releaseAfterZh;
/** 连接几段话的标点（t.ui.join） */
export interface Joiners {
  list: string;
  comma: string;
  clause: string;
}

/** 一条发布后面那一句；没有可说的（别的种类、以前的发布、背后没有看得到请求的服务）为空串 */
export function releaseAfterText(after: ReleaseAfter | null | undefined, x: Texts, join: Joiners): string {
  if (!after) return "";
  const said = after.parts.flatMap((p, i) => {
    // 换版那一会儿主控可能比页面新：不认识的情形不写
    const text = p.kind ? fill(x.worse[p.state]?.[p.kind] ?? "", { n: p.failed }) : p.state === "watching" && p.minutes === 0 ? x.justNow : fill(x.plain[p.state] ?? "", { n: p.minutes });
    if (!text) return [];
    // 换版时慢过、错过的，最后合起来说一句之后没有变差；接着就是没有变差的那几个时，那一句就是它
    if (p.state === "fine" && after.parts[i - 1]?.state === "blip") return [text];
    const over = p.state === "blip" && !["blip", "fine"].includes(after.parts[i + 1]?.state) ? [x.plain.fine] : [];
    if (after.services === 1) return [text, ...over];
    if (p.names.length > 0) return [fill(p.more > 0 ? x.namedMore : x.named, { names: p.names.join(join.list), n: p.count, text }), ...over];
    return [p.count < after.services ? fill(x.some, { n: p.count, text }) : text, ...over];
  });
  const lead = after.services > 1 ? [fill(x.services, { n: after.services })] : [];
  return [...lead, said.join(join.comma)].filter(Boolean).join(" · ");
}

/** 服务清单行里那一句：什么时候发布的、哪几项从多少到多少；没有变差、已经好了的（后端不给）为空串 */
export function releaseWorseText(o: ReleaseOutcome | null | undefined, x: Texts, units: typeof servicesZh.units, join: Joiners, now: Date): string {
  if (!o || o.worse.length === 0) return "";
  const what = o.worse.map((m) => {
    const show = (v: number | null) => (v === null ? "" : m.metric === "errorPct" ? `${Number(v.toFixed(2))}%` : msText(v, units));
    if (m.kind === "gone") return fill(x.row.gone, { before: m.before ?? "", after: m.after });
    const params = { metric: m.metric === "p95Ms" ? "P95" : "P99", before: show(m.before), after: show(m.after), usual: show(m.usual) };
    const known = m.before !== null;
    return fill(m.kind === "errors" ? (known ? x.row.errors : x.row.errorsUsual) : known ? x.row.slower : x.row.slowerUsual, params);
  });
  return fill(x.row.lead, { at: shortDateTime(o.at, now), what: what.join(join.clause) });
}
