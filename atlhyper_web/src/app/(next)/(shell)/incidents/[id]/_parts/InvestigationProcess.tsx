"use client";

/** 收起的「调查过程」：每一步查了什么、谁发起、用时与模型、以前的几次，以及重新调查与补充说明重新调查两个按钮 */
import type { IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { delayLabel } from "@/ui/incidents/format";
import { Fold } from "./Fold";
import { FreshInvestigateButton } from "./FreshInvestigateButton";
import { InvestigationHistory } from "./InvestigationHistory";
import { InvestigationSteps } from "./InvestigationSteps";
import { ReinvestigateButton } from "./ReinvestigateButton";

/** 这一次是谁、带了什么说明发起的；自动发起的不写 */
export function Requester({ x }: { x: IncidentInvestigation }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  if (x.note) return <p className="xs mut2">{x.requestedBy ? fill(s.byNote, { who: x.requestedBy, note: x.note }) : fill(s.byNoteNoWho, { note: x.note })}</p>;
  if (x.requestedBy) return <p className="xs mut2">{fill(s.by, { who: x.requestedBy })}</p>;
  return null;
}

export function InvestigationProcess({ id, x }: { id: string; x: IncidentInvestigation }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  const f = t.ui.incidentPage.folds;
  const now = useNow(60_000);
  const took = delayLabel(x.durationMs / 1000, t.ui.incidents.chain.delay);
  const aside = [fill(f.processAside, { n: x.steps.length, d: took, model: x.model }), x.history.length > 0 && fill(f.processHistory, { n: x.history.length })].filter(Boolean).join(" · ");
  return (
    <Fold title={f.process} aside={<span>{aside}</span>}>
      <div className="inv">
        <InvestigationSteps steps={x.steps} open />
        <Requester x={x} />
        <p className="inv-meta">{fill(s.meta, { time: shortDateTime(x.startedAt, now), d: took, model: x.model })}</p>
        <InvestigationHistory history={x.history} />
        <div className="row wrap">
          <FreshInvestigateButton id={id} />
          <ReinvestigateButton id={id} maxLength={x.noteMaxLength} initialNote={x.lastFailure?.note} />
        </div>
        <p className="xs mut2">{s.reinvestigateDiff}</p>
      </div>
    </Fold>
  );
}
