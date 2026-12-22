/**
 * 事件列表上方那条的「最近一次计划内的中断」（纯函数）：一次路由器重启会同时断开二十几个对象，写带出几起、各怎样，不只写其中一起。
 * 哪几起算同一次、各种状态几起、断了多久都由后端给（latestExpected），这里只选句子。
 */
import type { components } from "@/types/api.gen";
import { fill } from "@/ui/format/template";
import { durationLabel, type DurationUnits } from "@/ui/incidents/format";
import { expectedCause, type ExpectedCopy } from "./expected";

export type ExpectedRound = components["schemas"]["ExpectedRound"];

const STATES = ["recovered", "clearing", "lost", "overdue"] as const;

export function expectedRoundText(x: ExpectedRound, copy: ExpectedCopy, units: DurationUnits, stamp: (iso: string) => string): string {
  const r = copy.list.round;
  const params = { cause: expectedCause(x.expected, copy), at: stamp(x.startedAt), total: x.total };
  const one = x.total === 1;
  const turned = x.overdue > 0 ? [fill(r.states.overdue, { n: x.overdue })] : [];
  if (x.ongoing > 0) {
    if (one) return fill(r.liveOne, params);
    return [fill(r.live, params), fill(r.states.ongoing, { n: x.ongoing }), ...turned].join(r.joiner);
  }
  const present = STATES.filter((s) => x[s] > 0);
  const states = one || present.length === 1 ? present.map((s) => (one ? r.stateOne[s] : r.stateAll[s])) : present.map((s) => fill(r.states[s], { n: x[s] }));
  const head =
    x.shortestSeconds === null || x.longestSeconds === null
      ? fill(one ? r.pastOneUnknown : r.pastUnknown, params)
      : fill(one ? r.pastOne : r.past, { ...params, d: spanLabel(x.shortestSeconds, x.longestSeconds, r.span, units) });
  return [head, ...states].join(r.joiner);
}

/** 最短到最长；写出来一样时只写一次 */
function spanLabel(shortest: number, longest: number, template: string, units: DurationUnits): string {
  const [a, b] = [durationLabel(shortest, units), durationLabel(longest, units)];
  return a === b ? a : fill(template, { a, b });
}
