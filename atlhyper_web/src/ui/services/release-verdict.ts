/**
 * 发布后变没变坏的那一句：判法与门槛都在后端（按发布那一刻记下的这个服务平时的范围判，样本门槛随接口下发），这里只拼文案。
 */
import type { components } from "@/types/api.gen";
import type { servicesZh } from "@/i18n/locales/ui-services-zh";
import { msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";

type Compare = Pick<components["schemas"]["ReleaseCompare"], "verdict" | "settled" | "switching">;
type Verdict = components["schemas"]["ReleaseVerdict"];
type Texts = typeof servicesZh.detail.releases;
type Units = typeof servicesZh.units;

interface Said {
  tone: "" | "ok" | "crit";
  text: string;
}

/** 判成什么；换版那几分钟慢过、错过的，碰巧高过的，另写一句 */
export function releaseVerdictText(cmp: Compare | null | undefined, limits: { minutes: number; requests: number }, r: Texts, units: Units): Said | null {
  if (!cmp?.verdict) return null;
  const v = cmp.verdict;
  const main = v.status === "blip" ? { tone: "ok" as const, text: "" } : v.status === "few_samples" && cmp.settled ? { tone: "" as const, text: fill(r.verdictFewAfterSwitch, limits) } : verdictOf(v, limits, r, units);
  const said = v.metrics.flatMap((m) => {
    if (m.blip && cmp.switching) return [fill(m.metric === "errorPct" ? r.verdictBlipErrors : r.verdictBlipSlower, { ...cmp.switching })];
    const why = m.byChance ? [r.verdictByChance, r.verdictByChanceErrors] : m.slight ? [r.verdictSlight, r.verdictSlight] : m.daily ? [r.verdictDaily, r.verdictDaily] : m.mix ? [r.verdictMix, r.verdictMixErrors] : null; // 高过上沿、可是不算变差的：为什么
    if (why) return [fill(why[m.metric === "errorPct" ? 1 : 0], { metric: r.verdictNames[m.metric] ?? m.metric, after: shown(m.metric, m.after, units), high: shown(m.metric, m.high, units) })];
    return [];
  });
  return { tone: main.tone, text: [main.text, ...said, v.status === "blip" ? r.verdictBlipOver : ""].filter(Boolean).join(r.sentenceSep) };
}

/** 高过上沿、可是不算变差的 */
const over = (m: Verdict["metrics"][number]) => m.byChance || m.slight || m.daily || m.mix;

const shown = (metric: string, n: number, units: Units) => (metric === "p99Ms" ? msText(n, units) : `${Number(n.toFixed(2))}%`);

function verdictOf(v: Verdict, limits: { minutes: number; requests: number }, r: Texts, units: Units): Said {
  const value = (metric: string, n: number) => shown(metric, n, units);
  const names = (pick: (m: Verdict["metrics"][number]) => boolean) => v.metrics.filter(pick).map((m) => r.verdictNames[m.metric] ?? m.metric).join(r.verdictNameSep);
  const parts = (pick: (m: Verdict["metrics"][number]) => boolean) =>
    v.metrics.filter(pick).map((m) => m.metric === "requests" ? fill(r.verdictGone, { after: m.after, high: m.high }) : fill(r.verdictMetric, { metric: r.verdictNames[m.metric] ?? m.metric, after: value(m.metric, m.after), high: value(m.metric, m.high) })).join(r.verdictSep);
  switch (v.status) {
    case "worse":
      return { tone: "crit", text: fill(r.verdictWorse, { parts: parts((m) => m.worse) }) };
    case "already":
      return { tone: "", text: fill(r.verdictAlready, { parts: parts((m) => m.already) }) };
    case "better":
      return { tone: "ok", text: fill(r.verdictBetter, { metrics: names((m) => m.already) }) };
    case "normal":
      return { tone: "ok", text: v.metrics.every(over) && v.metrics.length > 0 ? "" : fill(r.verdictNormal, { metrics: names((m) => !over(m)) }) };
    case "few_samples":
      return { tone: "", text: fill(r.verdictFewSamples, { minutes: limits.minutes, requests: limits.requests }) };
    case "not_recorded":
      return { tone: "", text: r.verdictNotRecorded };
    default:
      return { tone: "", text: r.verdictNoBaseline };
  }
}
