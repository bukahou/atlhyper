"use client";

/**
 * 查完的结论：查清没有、什么时候查完；原因、来龙去脉、建议这样改。
 * 原因分直接原因与根本原因两行（CauseRows）；以前的报告只有一段话，照旧整段显示、没查清的写最可能与缺什么，⛔ 不从文字里拆出两样。
 * 查的时候事件就已恢复或又开始新的一轮、是上一轮的结论时，在最上面写明是按几点的情况查的；之后又查过一次没查完、又有几起加入这一组时，在最上面各说一行
 */
import type { IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { aiCodeMessage } from "@/lib/ai-error";
import { conclusionNote } from "@/lib/incident/advice";
import { staleConclusionText } from "@/lib/incident/cogroup";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { delayLabel, isPlanned } from "@/ui/incidents/format";
import { lastFailureLines } from "@/ui/incidents/investigation-failure";
import { CauseRows, Confidence, LONG_CAUSE } from "./CauseRows";
import { FixSection } from "./FixSection";
import { MomentLine } from "./MomentLine";
import { RejectedPoints } from "./RejectedPoints";

/** 「缺什么」最多列几条还不确定的（全部在「查到了什么」里） */
const MISSING_MAX = 2;

export function Conclusion({ x, inv, now }: { x: IncidentDetail; inv: IncidentInvestigation; now: Date }) {
  const { t } = useI18n();
  const m = t.ui.incidentPage.main;
  const s = t.ui.incidents.investigation;
  const f = inv.findings;
  const finished = shortDateTime(inv.startedAt, now);
  const last = lastFailureLines(inv.lastFailure, finished, s, (code) => aiCodeMessage(code, t.aiops.ai));
  const stale = staleConclusionText(inv.groupJoinedAfter, s.groupJoined);
  const note = conclusionNote(inv, m.asOf, (iso) => shortDateTime(iso, now));
  return (
    <>
      <div className="if-cause">
        {note && <p className="inv-lastfail warn" role="status">{note}</p>}
        {stale && <p className="inv-lastfail mut2" role="status">{stale}</p>}
        {last && (
          <div className="inv-lastfail" role="status">
            <p className="mut2">{last.head}</p>
            {last.note && <p className="xs mut2">{last.note}</p>}
            <RejectedPoints points={inv.lastFailure?.rejections ?? []} />
          </div>
        )}
        <div className="if-top">
          <b>{!inv.structured ? m.legacy : m[inv.conclusion || "found"]}</b>
          {inv.structured && !f.causes && <Confidence value={f.confidence} low={inv.conclusion === "unclear"} />}
          <span>{fill(m.finished, { at: finished, d: delayLabel(inv.durationMs / 1000, t.ui.incidents.chain.delay) })}</span>
        </div>
        {f.causes ? <CauseRows causes={f.causes} /> : <CauseParagraph f={f} unclear={inv.conclusion === "unclear"} />}
        {!inv.structured && <p className="xs mut2">{s.legacy}</p>}
        <MomentLine moments={inv.moments} planned={isPlanned(x)} now={now} />
      </div>
      <FixSection id={x.id} reportId={inv.reportId} fixes={f.codeFixes ?? []} />
    </>
  );
}

/** 以前的报告：原因是一整段（直接原因与根本原因写在一起），整段显示；没查清的写最可能与缺什么 */
function CauseParagraph({ f, unclear }: { f: IncidentInvestigation["findings"]; unclear: boolean }) {
  const { t } = useI18n();
  const m = t.ui.incidentPage.main;
  const cause = f.rootCause.statement || f.summary;
  const missing = unclear ? f.open.slice(0, MISSING_MAX) : [];
  return (
    <dl className="if-why">
      <dt>{unclear ? m.likely : m.cause}</dt>
      <dd className={cause.length > LONG_CAUSE ? "long" : undefined}>{cause}</dd>
      {f.summary && f.summary !== cause && (
        <>
          <dt aria-hidden="true" />
          <dd className="sub">{f.summary}</dd>
        </>
      )}
      {missing.length > 0 && (
        <>
          <dt>{m.missing}</dt>
          <dd className="sub">{missing.map((p) => <span key={p.statement} className="if-line">{p.statement}</span>)}</dd>
        </>
      )}
    </dl>
  );
}
