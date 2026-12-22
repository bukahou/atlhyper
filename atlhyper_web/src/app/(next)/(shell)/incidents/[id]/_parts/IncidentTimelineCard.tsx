"use client";

/**
 * 时间线（后端合并好的变化与检测）：时刻、种类、附带的风险 / 严重度 / 合并了几条检测；认领转交与方案的几步写成谁做了什么；
 * 计划内的中断转成正常故障的写明为什么；没有自动调查的写明原因（额度用完时写哪个用途、哪一项、什么时候恢复）。
 */
import type { IncidentDetail } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fillTemplate } from "@/lib/incident/view-format";
import { fill } from "@/ui/format/template";
import { shortDateTime, spanText } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Card, Empty } from "@/ui/primitives/layout";
import { isPlanned } from "@/ui/incidents/format";
import { planTimelineText } from "@/ui/incidents/owner-text";
import { followedByText } from "@/lib/incident/neighbors";
import { severityCapText } from "@/lib/incident/severity-cap";
import { groupedSkipText } from "@/lib/incident/cogroup";
import { budgetSkipText } from "@/lib/incident/budget-skip";
import { freshConclusionSkipText } from "@/lib/incident/fresh-conclusion-skip";
import { quickRecoverySkipText } from "@/lib/incident/quick-recovery-skip";
import { expectedTimelineText } from "@/lib/incident/expected";
import { failedTimelineText } from "@/ui/incidents/investigation-failure";
import { aiCodeMessage } from "@/lib/ai-error";
import { UiLink } from "@/ui/primitives/basic";
import { paths } from "@/ui/paths";
import { timelineGapsText } from "@/ui/plans/gaps-text";

export function IncidentTimelineCard({ detail }: { detail: IncidentDetail }) {
  const { t } = useI18n();
  const d = t.aiops.detail;
  const sev = t.aiops.severityLevel as Record<string, string>;
  const now = useNow(60_000);
  const owner = t.ui.incidents.owner.timeline;
  const planCopy = t.ui.incidents.owner.planTimeline;
  const planCodes = t.ui.incidents.plans.codes;
  const changeNames = t.ui.resources.change.planChange;
  const items = detail.timelineView;
  const planned = isPlanned(detail);
  return (
    <Card title={d.timelineTitle} className="c12">
      {items.length === 0 ? (
        <Empty>{d.timelineEmpty}</Empty>
      ) : (
        <ol className="tl wide">
          {items.map((x, i) => {
            const extra: string[] = [];
            if (x.kind === "severity_raised" && x.severity) extra.push(fillTemplate(d.timelineSeverityRaisedTo, { severity: sev[x.severity] ?? x.severity }));
            if (x.kind === "condition_matched" && x.severity) extra.push(fillTemplate(d.timelineSeverity, { severity: sev[x.severity] ?? x.severity }));
            if (x.risk !== null && x.risk !== undefined) extra.push(fillTemplate(d.timelineRisk, { risk: Math.round(x.risk) }));
            if (x.kind === "anomaly" && x.count) extra.push(fillTemplate(d.timelineAnomalyMerged, { count: x.count, first: shortDateTime(x.firstAt, now), last: shortDateTime(x.lastAt, now) }));
            if (x.plan?.code && planCodes[x.plan.code]) extra.push(planCodes[x.plan.code]);
            if (x.plan) {
              const gaps = timelineGapsText(x.kind, x.plan.gaps, t.ui.incidents.plans.gaps);
              if (gaps) extra.push(gaps);
            }
            const expectedText = expectedTimelineText(x, planned, t.ui.expected);
            const planText = planTimelineText(x, planCopy, changeNames, t.ui.incidents.owner.someone);
            return (
              <li key={`${x.at}-${x.kind}-${i}`}>
                <time>{shortDateTime(x.at, now)}</time>
                <i className={`dot${(x.kind === "escalated" && !planned) || x.kind === "severity_raised" || x.kind === "expected_overdue" ? " crit" : x.kind === "anomaly" || x.kind === "investigation_failed" ? " warn" : planText ? " acc" : ""}`} />
                <span>
                  {planText
                    ? planText
                    : expectedText
                    ? expectedText
                    : owner[x.kind]
                    ? fill(owner[x.kind], { actor: x.actor || t.ui.incidents.owner.someone, target: x.target || t.ui.incidents.owner.someoneElse })
                    : x.kind === "investigation_failed" && x.failure
                    ? failedTimelineText(x.failure, x.actor, d.timelineInvestigationFailed, (code) => aiCodeMessage(code, t.aiops.ai), t.ui.incidents.owner.someone, t.ui.incidents.investigation)
                    : x.kind === "severity_capped" && x.cap
                    ? severityCapText(x.cap, d.timelineSeverityCapped, sev, d.timelineKind.severity_capped)
                    : x.kind === "followed_by" && x.followedBy
                    ? followedByText(x.followedBy, d, t.ui.incidents.duration)
                    : x.kind === "investigation_skipped" && x.skip?.reason === "grouped"
                    ? groupedSkipText(x.skip, d)
                    : x.kind === "investigation_skipped" && x.skip?.reason === "quick_recovery"
                    ? quickRecoverySkipText(x.skip, d, t.ui.incidents.duration)
                    : x.kind === "investigation_skipped" && x.skip?.reason === "fresh_conclusion"
                    ? freshConclusionSkipText(x.skip, shortDateTime(x.skip.lastAt, now), d)
                    : x.kind === "investigation_skipped" && x.skip?.reason === "budget" && x.skip.budget
                    ? budgetSkipText(x.skip.budget, d, t.ui.ai.roles, (iso) => shortDateTime(iso, now))
                    : x.kind === "investigation_skipped" && x.skip
                    ? fill(d.timelineInvestigationSkipped[x.skip.scope === "subject" ? "daily_cap_subject" : x.skip.reason] ?? d.timelineKind.investigation_skipped, {
                        time: shortDateTime(x.skip.lastAt, now),
                        after: spanText(x.skip.afterSeconds, t.ui.notify.duration),
                        n: x.skip.runs,
                        perDay: x.skip.perDay,
                        trigger: d.timelineSkipTriggers[x.skip.trigger ?? ""] ?? "",
                      })
                    : x.kind === "condition_matched" && x.detector
                      ? fill(d.timelineDetectorMatched, { name: t.ui.notify.cond.builtin.names[x.detector.key] ?? x.detector.key, host: x.detector.target })
                      : x.kind === "condition_matched" && x.conditionHidden
                        ? d.timelineConditionMatchedHidden
                        : x.kind === "condition_matched" && x.condition
                        ? fill(d.timelineConditionMatched, { condition: x.condition })
                        : x.kind === "note" && x.reason === "unreadable"
                        ? d.timelineUnreadable
                        : (d.timelineKind[x.kind] ?? d.timelineUnknownKind)}
                  {x.kind === "followed_by" && x.followedBy && (
                    <>
                      {" · "}
                      <UiLink href={paths.incident(x.followedBy.nextIncidentId)} className="mono">{d.nextIncident.view}</UiLink>
                    </>
                  )}
                  {x.kind === "investigation_skipped" && x.skip?.reason === "linked" && x.skip.rootIncidentId && (
                    <>
                      {" · "}
                      <UiLink href={paths.incident(x.skip.rootIncidentId)} className="mono">{t.aiops.grouping.viewRoot}</UiLink>
                    </>
                  )}
                  {x.kind === "investigation_skipped" && x.skip?.reason === "grouped" && x.skip.groupIncidentId && (
                    <>
                      {" · "}
                      <UiLink href={paths.incident(x.skip.groupIncidentId)} className="mono">{t.ui.incidents.coGroup.view}</UiLink>
                    </>
                  )}
                  {x.note && <span className="mut2"> · “{x.note}”</span>}
                  {extra.length > 0 && <span className="mut2"> · {extra.join(" · ")}</span>}
                </span>
              </li>
            );
          })}
        </ol>
      )}
    </Card>
  );
}
