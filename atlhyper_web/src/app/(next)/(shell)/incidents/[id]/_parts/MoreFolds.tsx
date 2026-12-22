"use client";

/** 收起的几块：复盘、调查过程、归到这一起下的与被连带的、同时出问题的、证据、以前类似的、涉及的对象、恢复之后的规则 */
import type { IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { observationText, recurRuleText } from "@/lib/incident/round";
import { verdictMetaParts } from "@/lib/incident/view-format";
import { isPlanned } from "@/ui/incidents/format";
import { Fold } from "./Fold";
import { IncidentCoGroupCard } from "./IncidentCoGroupCard";
import { IncidentEvidenceCard } from "./IncidentEvidenceCard";
import { IncidentLinksCard } from "./IncidentLinksCard";
import { IncidentMembersCard } from "./IncidentMembersCard";
import { IncidentSimilarCard } from "./IncidentSimilarCard";
import { InvestigationProcess } from "./InvestigationProcess";
import { PostmortemCard } from "./PostmortemCard";

export function MoreFolds({ x, investigation, now }: { x: IncidentDetail; investigation: IncidentInvestigation | undefined; now: Date }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  const d = t.aiops.detail;
  const rule = recurRuleText(x, d, t.ui.insight.span);
  return (
    <section className="card c12">
      <PostmortemCard incident={{ id: x.id, subjectName: x.subjectName, severityLabel: s.severity[x.severity] ?? x.severity, startedAt: x.startedAt, planned: isPlanned(x) }} />
      {investigation?.status === "done" && <InvestigationProcess id={x.id} x={investigation} />}
      <IncidentLinksCard detail={x} />
      <IncidentCoGroupCard detail={x} />
      <IncidentEvidenceCard detail={x} />
      <IncidentSimilarCard detail={x} />
      <IncidentMembersCard detail={x} />
      <Fold title={t.ui.incidentPage.folds.rule} aside={<span>{rule}</span>}>
        <div className="card-bd sm mut">
          <p>{rule}</p>
          {x.observation && <p>{observationText(x.observation, d, now)}</p>}
          <p>{verdictMetaParts(x, d, s.duration, now).join(" · ")}</p>
        </div>
      </Fold>
    </section>
  );
}
