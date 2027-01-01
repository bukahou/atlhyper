/**
 * 方案「怎么算达标」写成话（纯函数，只做展示映射与单位格式化）：条件、阈值、平时值都由后端给，
 * 这里只按指标套句子；毫秒取整、错误率写成百分数。另把后端给的「最少请求数」与「这次不判服务指标」的原因写出来。
 */
import type { ActionPlan } from "@/api/plans";
import type { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { fill } from "@/lib/format/template";

type PlanTexts = (typeof incidentsZh)["plans"];
type Criterion = ActionPlan["criteria"][number];

const percent = (v: number) => `${Number((v * 100).toFixed(2))}%`;

/** 一条条件的数按指标的单位写 */
function amount(c: Pick<Criterion, "metric">, v: number): string {
  return c.metric === "service.error_rate" ? percent(v) : String(Math.round(v));
}

type Unmet = ActionPlan["steps"][number]["unmet"];

/** 下结论时没达标（或没法判）的条件写成一句：几个服务各判各的，按服务写清是哪个；没有为空串 */
export function unmetText(list: Unmet, s: PlanTexts): string {
  if (list.length === 0) return "";
  const one = (r: Unmet[number]) => {
    if (r.outcome !== "not_met" || r.actual === null) {
      const name = fill(s.unmet.name[r.metric], { service: r.service });
      return fill(s.unmet.unjudged[r.outcome === "not_met" ? "no_data" : r.outcome], { name, n: r.samples });
    }
    const v = r.metric === "workload.available" ? percent(r.actual) : amount(r, r.actual);
    return fill(s.unmet.notMet[r.metric], { service: r.service, v, limit: amount(r, r.value) });
  };
  return fill(s.unmet.lead, { list: list.map(one).join(s.unmet.sep) });
}

/** 方案下结论的那一步（没达标要改回、或记失败）没算达标的条件 */
export function planUnmet(p: ActionPlan): Unmet {
  return p.steps.find((st) => st.status !== "rolled_back" && st.unmet.length > 0)?.unmet ?? [];
}

/** 条件逐条写成话 */
export function criteriaLines(p: ActionPlan, s: PlanTexts): string[] {
  return p.criteria.map((c) => fill(s.criteria[c.metric] ?? c.metric, { service: c.service, v: amount(c, c.value), base: amount(c, c.baseline) }));
}

/** 条件之外要说明的：判服务指标的规则（最少请求数），或这次为什么不判服务指标 */
export function criteriaNotes(p: ActionPlan, s: PlanTexts): string[] {
  const notes: string[] = [];
  const minSamples = Math.max(0, ...p.criteria.map((c) => c.minSamples));
  if (minSamples > 0) notes.push(fill(s.minSamples, { n: minSamples }));
  if (p.criteriaNote) notes.push(s.criteriaNote[p.criteriaNote] ?? p.criteriaNote);
  return notes;
}

/** 「执行后盯 10 分钟」或「滚动完成后盯 10 分钟」（起算方式由后端给） */
export function watchText(p: ActionPlan, s: PlanTexts): string {
  return fill(s.watchFrom[p.watchFrom] ?? s.watchFrom.executed, { m: Math.round(p.watchSeconds / 60) });
}
