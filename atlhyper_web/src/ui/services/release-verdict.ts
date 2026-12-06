/**
 * 发布后变没变坏的那一句：判法与门槛都在后端（按发布那一刻记下的这个服务平时的范围判，样本门槛随接口下发），这里只拼文案。
 */
import type { components } from "@/types/api.gen";
import type { servicesZh } from "@/i18n/locales/ui-services-zh";
import { msText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";

type Verdict = components["schemas"]["ReleaseVerdict"];
type Texts = typeof servicesZh.detail.releases;
type Units = typeof servicesZh.units;

export function releaseVerdictText(v: Verdict | null | undefined, limits: { minutes: number; requests: number }, r: Texts, units: Units): { tone: "" | "ok" | "crit"; text: string } | null {
  if (!v) return null;
  const value = (metric: string, n: number) => (metric === "p99Ms" ? msText(n, units) : `${Number(n.toFixed(2))}%`);
  switch (v.status) {
    case "worse": {
      const parts = v.metrics.filter((m) => m.worse).map((m) => fill(r.verdictMetric, { metric: r.verdictNames[m.metric] ?? m.metric, after: value(m.metric, m.after), high: value(m.metric, m.high) }));
      return { tone: "crit", text: fill(r.verdictWorse, { parts: parts.join(r.verdictSep) }) };
    }
    case "normal":
      return { tone: "ok", text: fill(r.verdictNormal, { metrics: v.metrics.map((m) => r.verdictNames[m.metric] ?? m.metric).join(r.verdictNameSep) }) };
    case "few_samples":
      return { tone: "", text: fill(r.verdictFewSamples, { minutes: limits.minutes, requests: limits.requests }) };
    case "not_recorded":
      return { tone: "", text: r.verdictNotRecorded };
    default:
      return { tone: "", text: r.verdictNoBaseline };
  }
}
