"use client";

/**
 * 「为什么」：一句大字（直接原因），下面「再往前」（根本原因），依据逐条；不确定的打问号列在同一处。
 * 正在查、没查完、没查过说现在知道的与能做的；计划内的说为什么断；没有读结论的权限时一处说清要什么权限。
 * 最后一句是「主要是谁」（WhoUsed）。把握只写查清了 / 多半是这样 / 没查清，不写百分数。原因只在这里说一遍；没查清的可以补充说明再查一次；还没好、又没有什么可做的，最后一行写没有给出建议
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { IncidentChain, IncidentDetail, IncidentInvestigation, InvestigationPoint } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { aiCodeMessage } from "@/lib/ai/ai-error";
import { conclusionNote } from "@/lib/incident/advice";
import { staleConclusionText } from "@/lib/incident/cogroup";
import { basisOf, whyOf } from "@/lib/incident/why";
import type { MainKind } from "@/lib/incident/page";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { INVESTIGATION_ANCHOR } from "@/ui/incidents/EvidencePanel";
import { delayLabel, isActive } from "@/lib/incident/format";
import { lastFailureLines } from "@/ui/incidents/investigation-failure";
import { Icon } from "@/ui/primitives/icons";
import { Card } from "@/ui/primitives/layout";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedCause, Planned } from "./CauseOther";
import { PendingBody } from "./PendingBody";
import { ReinvestigateButton } from "./ReinvestigateButton";
import { RejectedPoints } from "./RejectedPoints";
import { WhoUsed } from "./WhoUsed";

interface Props {
  x: IncidentDetail;
  kind: MainKind;
  investigation: UseQueryResult<IncidentInvestigation>;
  chain: IncidentChain | undefined;
  now: Date;
  /** 右边一样都没有：没有方案，也没有建议 */
  nothingToDo: boolean;
  /** 看「怎么传开的」里的哪一处 */
  onSeeLane: (lane: string) => void;
}

export function WhyCard({ x, kind, investigation, chain, now, nothingToDo, onSeeLane }: Props) {
  const { t } = useI18n();
  const w = t.ui.glance.why;
  const inv = investigation.data?.status === "done" ? investigation.data : undefined;
  const aside = inv && kind !== "planned" && kind !== "locked" ? fill(w.took, { state: inv.structured ? w.clear[inv.conclusion || "found"] : w.clear.legacy, d: delayLabel(inv.durationMs / 1000, t.ui.incidents.chain.delay) }) : "";
  return (
    <Card id={INVESTIGATION_ANCHOR} title={w.title} aside={aside && <span>{aside}</span>} className="g-why">
      {kind === "planned" ? (
        <Planned x={x} now={now} />
      ) : kind === "locked" ? (
        <LockedCause x={x} />
      ) : (
        // 详情说查到哪一步比调查结果旧（调查结果查的时候 3 秒一刷）：以调查结果为准
        <QueryBlock query={investigation}>{(data) => (data.status === "done" ? <Conclusion inv={data} chain={chain} now={now} onSeeLane={onSeeLane} noAdvice={nothingToDo && isActive(x.state)} id={x.id} /> : <PendingBody x={x} inv={data} chain={chain} now={now} />)}</QueryBlock>
      )}
      <WhoUsed incidentId={x.id} />
    </Card>
  );
}

/** 依据先列几条，其余点开 */
const BASIS_MAX = 4;

function Conclusion({ id, inv, chain, now, noAdvice, onSeeLane }: { id: string; inv: IncidentInvestigation; chain: IncidentChain | undefined; now: Date; noAdvice: boolean; onSeeLane: (lane: string) => void }) {
  const { t } = useI18n();
  const w = t.ui.glance.why;
  const why = whyOf(inv, w);
  const basis = basisOf(inv.findings, chain);
  const shown = basis.known.slice(0, BASIS_MAX);
  const rest = basis.known.slice(BASIS_MAX);
  const line = (p: InvestigationPoint, sure: boolean, lane: string) => (
    <li key={`${sure}-${p.statement}`}>
      <Icon name={sure ? "check" : "question"} className={sure ? "y" : "q"} />
      <span>
        <b>{p.statement}</b>
        {p.basis && <span className="sub">{p.basis}</span>}
      </span>
      {lane ? <button type="button" className="ed-link" onClick={() => onSeeLane(lane)}>{w.see} →</button> : <span />}
    </li>
  );
  return (
    <div className="card-bd g-why-bd">
      <div>
        <Notices inv={inv} now={now} />
        <p className="g-cause">{why.lead}</p>
        {why.further && <p className="g-further">{why.further}</p>}
        {!inv.structured && <p className="xs mut2">{t.ui.incidents.investigation.legacy}</p>}
        {(inv.conclusion === "unclear" || inv.conclusion === "partial") && (
          <div className="g-again">
            <span>{t.ui.incidentPage.main.rerunLead}</span>
            <ReinvestigateButton id={id} maxLength={inv.noteMaxLength} initialNote={inv.lastFailure?.note} />
          </div>
        )}
        {noAdvice && <p className="mut2 sm g-noadvice">{t.ui.glance.todo.none}</p>}
      </div>
      {(basis.known.length > 0 || basis.open.length > 0) && (
        <div>
          <ul className="g-basis">
            {shown.map((b) => line(b.point, true, b.lane))}
            {basis.open.map((p) => line(p, false, ""))}
          </ul>
          {rest.length > 0 && (
            <details className="g-rest">
              <summary>{fill(w.more, { n: rest.length })}</summary>
              <ul className="g-basis">{rest.map((b) => line(b.point, true, b.lane))}</ul>
            </details>
          )}
        </div>
      )}
    </div>
  );
}

/** 查的时候事件已变了、之后又有几起加入这一组、之后又查过一次没查完：各说一行 */
function Notices({ inv, now }: { inv: IncidentInvestigation; now: Date }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  const last = lastFailureLines(inv.lastFailure, shortDateTime(inv.startedAt, now), s, (code) => aiCodeMessage(code, t.aiops.ai));
  const stale = staleConclusionText(inv.groupJoinedAfter, s.groupJoined);
  const note = conclusionNote(inv, t.ui.incidentPage.main.asOf, (iso) => shortDateTime(iso, now));
  return (
    <>
      {note && <p className="inv-lastfail warn" role="status">{note}</p>}
      {stale && <p className="inv-lastfail mut2" role="status">{stale}</p>}
      {last && (
        <div className="inv-lastfail" role="status">
          <p className="mut2">{last.head}</p>
          {last.note && <p className="xs mut2">{last.note}</p>}
          <RejectedPoints points={inv.lastFailure?.rejections ?? []} />
        </div>
      )}
    </>
  );
}
