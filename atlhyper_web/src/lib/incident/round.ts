/**
 * 故障链时间轴覆盖的这一轮、变更比开始早多久、再出问题算不算同一起，写成一句（纯函数）：段号、起止、秒数与规则都是后端给的，这里只填模板。
 */
import type { IncidentChain } from "@/api/aiops";
import type { IncidentRecurRule } from "@/types/incident-view";
import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import { clockText, rangeText, shortDateTime, windowText } from "@/lib/format/time";
import { durationLabel, type DurationUnits } from "@/lib/incident/format";
import { fillTemplate } from "./view-format";

type RoundTexts = { roundAxis: string; roundAxisOne: string; roundSegment: string; roundSegmentOpen: string };
type BeforeTexts = { beforeStart: string; beforeRoundStart: string };

/** 图下那一句：时间轴是这一轮（第几段到第几段）与各段的起止；没复发过为空串 */
export function roundAxisText(round: IncidentChain["round"], texts: RoundTexts): string {
  if (!round) return "";
  const segments = round.segments
    .map((s) =>
      s.endedAt
        ? fillTemplate(texts.roundSegment, { n: s.episode, range: rangeText(s.startedAt, s.endedAt) })
        : fillTemplate(texts.roundSegmentOpen, { n: s.episode, start: clockText(Date.parse(s.startedAt), true) }),
    )
    .join(" · ");
  return round.firstEpisode === round.lastEpisode
    ? fillTemplate(texts.roundAxisOne, { n: round.lastEpisode, segments })
    : fillTemplate(texts.roundAxis, { from: round.firstEpisode, to: round.lastEpisode, segments });
}

/** 一条变更比开始早多久：复发过的（链上有这一轮）说「这一轮开始前」；不早于开始（后端不给）为空串 */
export function beforeStartText(seconds: number | undefined, round: boolean, texts: BeforeTexts, units: DurationUnits): string {
  if (seconds === undefined) return "";
  return fillTemplate(round ? texts.beforeRoundStart : texts.beforeStart, { d: durationLabel(seconds, units) });
}

/** 事件标题下那句说明：恢复后再出问题算不算同一起（按这起事件适用的那一种；门槛由后端给）。计划内的另分维护时段：到时段结束才关 */
export function recurRuleText(
  x: { recurRule: IncidentRecurRule; recurWithinSeconds: number; expected?: { kind: string } | null },
  texts: IncidentDetailTranslations,
  span: { minutes: string; hours: string; days: string },
): string {
  if (x.recurRule === "expected" && x.expected?.kind === "window") return texts.recurRuleWindow;
  return fillTemplate(texts.recurRule[x.recurRule] ?? texts.recurRule.reopen, { within: windowText(x.recurWithinSeconds, span) });
}

/** 恢复观察中那一句：观察期几小时、到什么时刻没再出问题就关闭（观察期与预计关闭时刻都是后端给的）；
 * 观察期为 0 的（计划内的中断）：预计关闭的时刻还没到 = 要等维护时段结束，写到什么时候；否则只写等着关闭。不在恢复观察中为空串 */
export function observationText(
  obs: { periodSeconds: number; closeAt: string | null } | null | undefined,
  texts: Pick<IncidentDetailTranslations, "observation" | "observationNoTime" | "observationNone" | "observationWindow">,
  now: Date,
): string {
  if (!obs) return "";
  if (obs.periodSeconds === 0) {
    const waiting = obs.closeAt !== null && new Date(obs.closeAt).getTime() > now.getTime();
    return waiting ? fillTemplate(texts.observationWindow, { closeAt: shortDateTime(obs.closeAt, now) }) : texts.observationNone;
  }
  const hours = Math.round(obs.periodSeconds / 3600);
  return obs.closeAt ? fillTemplate(texts.observation, { hours, closeAt: shortDateTime(obs.closeAt, now) }) : fillTemplate(texts.observationNoTime, { hours });
}
