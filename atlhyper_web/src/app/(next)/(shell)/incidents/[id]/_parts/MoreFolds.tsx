"use client";

/** 收起的几块：经过、复盘、调查过程、归到这一起下的与被连带的、同时出问题的、证据、以前类似的、涉及的对象、恢复之后的规则 */
import { subjectNameOf } from "@/lib/incident/object-name";
import type { UseQueryResult } from "@tanstack/react-query";
import type { IncidentChain, IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { observationText, recurRuleText } from "@/lib/incident/round";
import { verdictMetaParts } from "@/lib/incident/view-format";
import { isPlanned } from "@/lib/incident/format";
import { EffectsFold } from "./spread/EffectsFold";
import { TimelineFold } from "./TimelineFold";
import { IncidentEvidenceCard } from "./cause/IncidentEvidenceCard";
import { IncidentSimilarCard } from "./cause/IncidentSimilarCard";
import { InvestigationProcess } from "./cause/InvestigationProcess";
import { PostmortemCard } from "./postmortem/PostmortemCard";

export function MoreFolds({ x, investigation, chain, now }: { x: IncidentDetail; investigation: IncidentInvestigation | undefined; chain: UseQueryResult<IncidentChain>; now: Date }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const d = t.aiops.detail;
  return (
    <section className="card c12">
      <TimelineFold query={chain} own={x.timelineView} moments={(investigation?.status === "done" ? investigation.moments : x.moments) ?? []} planned={isPlanned(x)} now={now}>
        <div className="card-bd sm mut">
          <p>{recurRuleText(x, d, t.ui.insight.span)}</p>
          {x.observation && <p>{observationText(x.observation, d, now)}</p>}
          <p>{verdictMetaParts(x, d, s.duration, now).join(" · ")}</p>
        </div>
      </TimelineFold>
      {investigation?.status === "done" && <InvestigationProcess id={x.id} x={investigation} />}
      {/* 以前几次已经直接放出来的，这里不再列一遍 */}
      {!x.showcase?.includes("repeats") && <IncidentSimilarCard detail={x} />}
      <EffectsFold x={x} now={now} />
      <IncidentEvidenceCard detail={x} />
      <PostmortemCard incident={{ id: x.id, shownName: subjectNameOf(x, t.ui.what), severityLabel: s.severity[x.severity] ?? x.severity, startedAt: x.startedAt, planned: isPlanned(x) }} />
    </section>
  );
}
