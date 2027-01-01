/**
 * 计划内的中断怎么显示（纯函数）：是不是计划内、什么时候转成了正常故障都由后端给（expected），这里只选句子、定颜色。
 * 计划内 = 后端给了 expected 且没有转过（overdueAt 为空）。
 */
import type { Incident } from "@/api/aiops";
import type { components } from "@/types/api.gen";
import type { IncidentTimelineItem } from "@/types/incident-view";
import type { expectedZh } from "@/i18n/locales/ui-expected-zh";
import type { Tone } from "@/ui/primitives/basic";
import { fill } from "@/lib/format/template";
import { isActive, isPlanned, SEVERITY_TONE, severityStrong } from "@/ui/incidents/format";

export type ExpectedCopy = typeof expectedZh;
type ExpectedView = components["schemas"]["IncidentExpected"];
type WithExpected = { expected?: ExpectedView | null };

/** 原因：哪一种 + 名字；没有名字时只写哪一种 */
export function expectedCause(e: Pick<ExpectedView, "kind" | "label">, copy: ExpectedCopy): string {
  return e.label ? fill(copy.cause[e.kind], { label: e.label }) : copy.causeUnnamed[e.kind];
}

export interface ExpectedNotice {
  text: string;
  /** 怎么对待它：到什么时候转成正常故障、通知与调查做不做 */
  rule: string;
}

/** 事件页顶上那一条；不是计划内开的为 null */
export function expectedNotice(
  x: WithExpected & Pick<Incident, "state" | "closeReason" | "clearing"> & { timelineView: Pick<IncidentTimelineItem, "kind" | "expected">[] },
  copy: ExpectedCopy,
  stamp: (iso: string) => string,
  now: Date,
): ExpectedNotice | null {
  const e = x.expected;
  if (!e) return null;
  const n = copy.notice;
  const cause = expectedCause(e, copy);
  if (e.overdueAt) {
    const reason = x.timelineView.filter((i) => i.kind === "expected_overdue").at(-1)?.expected?.reason;
    const why = reason ? (copy.overdueReason[reason] ?? "") : "";
    return { text: fill(why ? n.overdue : n.overdueNoReason, { cause, at: stamp(e.overdueAt), why }), rule: n.overdueRule };
  }
  const past = (state: string) => fill(n.past[e.kind], { cause, now: state });
  if (isActive(x.state)) {
    if (x.clearing) {
      // 维护时段里恢复的，最早到时段结束才关；别的在确认的那一会儿往往已过了截止时刻，不写到什么时候
      const untilEnd = e.kind === "window" && new Date(e.until).getTime() > now.getTime();
      return { text: past(n.clearing), rule: untilEnd ? fill(n.clearingWindowRule, { until: stamp(e.until) }) : n.clearingRule };
    }
    return { text: fill(n.active[e.kind], { cause }), rule: fill(n.activeRule, { until: stamp(e.until) }) };
  }
  return { text: past(x.closeReason === "stale" ? n.lost : n.recovered), rule: n.endedRule };
}

/** 时间线里与计划内有关的几条：转成正常故障的写为什么；计划内的恢复与关闭不提观察期。其余条目为 null（照平时的写） */
export function expectedTimelineText(item: Pick<IncidentTimelineItem, "kind" | "expected">, planned: boolean, copy: ExpectedCopy): string | null {
  const s = copy.timeline;
  if (item.kind === "expected_overdue" && item.expected) {
    const why = copy.overdueReason[item.expected.reason] ?? "";
    return fill(why ? s.overdue : s.overdueNoReason, { cause: expectedCause(item.expected, copy), why });
  }
  if (!planned) return null;
  if (item.kind === "recovery_started") return s.recovered;
  return item.kind === "closed" ? s.closed : null;
}

/** 统计卡「最近 7 天」的说明：严重的几起；有计划内的中断时另写不含几起（个数由后端给） */
export function last7dNoteText(
  data: { severeFrom: string; last7dSevere: number; expectedLast7d: number },
  copy: { severe: string; severity: Record<string, string> },
  expected: ExpectedCopy,
): string {
  const severe = fill(copy.severe, { sev: copy.severity[data.severeFrom] ?? data.severeFrom, n: data.last7dSevere });
  return data.expectedLast7d > 0 ? `${severe} · ${fill(expected.notCounted, { n: data.expectedLast7d })}` : severe;
}

export interface IncidentTones {
  severity: Tone;
  strong: boolean;
  state: Tone;
  /** 还在出问题、要人管：时长等用醒目的字 */
  hot: boolean;
}

/** 一起事件的几处颜色：计划内的中断全用灰的，不当故障标 */
export function incidentTones(x: WithExpected & { state: string; severity: string; clearing?: unknown }): IncidentTones {
  if (isPlanned(x)) return { severity: "", strong: false, state: "", hot: false };
  const live = isActive(x.state);
  return { severity: SEVERITY_TONE[x.severity] ?? "", strong: severityStrong(x.severity), state: x.clearing ? "warn" : live ? "crit" : "", hot: live };
}
