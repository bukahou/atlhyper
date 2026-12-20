"use client";

/**
 * AtlHyper 的调查：根因与把握、证实了 / 排除了 / 还不确定三栏（每条带依据）、代码三栏（有时；见 ReportCode）、下一步的改动、调查过程。
 * 没查过时可以开始调查（自动调查因额度用完没调用时写明是哪一项）；正在查时显示进行中与已完成的步骤（查询 3 秒一刷）。失败时按原因说明（交的报告被退回时写退回了几次、
 * 哪几栏不合格），并展开这一次的各步（交上去的改动与退回的各处）；各步已不在（主控重启后）时列出随失败存下的被退回各处，
 * 原因那句话指不指向下面由后端给的 rejectedAt 定。查完之后可以不带说明从头重新调查（不附上一次的结论），查完或失败时可以补充说明后重新调查，
 * 卡上写明这一次是谁、带了什么说明发起的，以前的几次收在「以前的调查」里。有结论之后再查没查完：结论仍是上一份，
 * 上面一行写明最近一次没查完的原因与那一次的补充说明（重新调查的输入框带着它）。要 ai.analyze，没有时原地上锁。
 */
import { aiCodeMessage } from "@/lib/ai-error";
import { toast } from "sonner";
import { useMutation, useQuery } from "@tanstack/react-query";
import type { IncidentInvestigation, InvestigationPoint } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { useSessionReady } from "@/hooks/useSessionReady";
import { investigationQuery } from "@/queries/aiops";
import { triggerAnalysisMutation } from "@/queries/aiops-ai";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { delayLabel } from "@/ui/incidents/format";
import { investigationFailureReason, lastFailureLines } from "@/ui/incidents/investigation-failure";
import { Btn, Tag, UiLink } from "@/ui/primitives/basic";
import type { IncidentCoGroup } from "@/types/incident-grouping";
import { coGroupLines, staleConclusionText } from "@/lib/incident/cogroup";
import { budgetSkipText } from "@/lib/incident/budget-skip";
import { adviceNote, adviceWrittenAt } from "@/lib/incident/advice";
import { paths } from "@/ui/paths";
import { Card } from "@/ui/primitives/layout";
import { Locked } from "@/ui/states/Locked";
import { INVESTIGATION_ANCHOR } from "@/ui/incidents/EvidencePanel";
import { setAskDraft } from "@/ui/ask/pending";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { AskButton } from "@/ui/ask/AskButton";
import { InvestigationHistory } from "./InvestigationHistory";
import { InvestigationSteps } from "./InvestigationSteps";
import { RejectedPoints } from "./RejectedPoints";
import { ReportCode } from "./ReportCode";
import { FreshInvestigateButton } from "./FreshInvestigateButton";
import { ReinvestigateButton } from "./ReinvestigateButton";

/** 这一次是谁、带了什么说明发起的；自动发起的不写 */
function Requester({ x }: { x: IncidentInvestigation }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  if (x.note) return <p className="xs mut2">{x.requestedBy ? fill(s.byNote, { who: x.requestedBy, note: x.note }) : fill(s.byNoteNoWho, { note: x.note })}</p>;
  if (x.requestedBy) return <p className="xs mut2">{fill(s.by, { who: x.requestedBy })}</p>;
  return null;
}

function Points({ points, empty }: { points: InvestigationPoint[]; empty: string }) {
  if (points.length === 0) return <p className="mut2">{empty}</p>;
  return (
    <ul>
      {points.map((p, i) => (
        <li key={i}>
          <b>{p.statement}</b>
          <small>{p.basis}</small>
        </li>
      ))}
    </ul>
  );
}

function Findings({ x, id }: { x: IncidentInvestigation; id: string }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  const now = useNow(60_000);
  const f = x.findings;
  const last = lastFailureLines(x.lastFailure, shortDateTime(x.startedAt, now), s, (code) => aiCodeMessage(code, t.aiops.ai));
  const stale = staleConclusionText(x.groupJoinedAfter, s.groupJoined);
  return (
    <div className="inv">
      {stale && (
        <div className="inv-lastfail" role="status">
          <p className="mut2">{stale}</p>
        </div>
      )}
      {last && (
        <div className="inv-lastfail" role="status">
          <p className="mut2">{last.head}</p>
          {last.note && <p className="xs mut2">{last.note}</p>}
          <RejectedPoints points={x.lastFailure?.rejections ?? []} />
        </div>
      )}
      <div className="inv-root">
        <span className="mut2">{s.root}</span>
        <b>{f.rootCause.statement || f.summary}</b>
        {x.structured && <Tag>{fill(s.confidence, { pct: Math.round(f.confidence * 100) })}</Tag>}
      </div>
      {x.structured ? (
        <>
          {f.summary && <p className="inv-sum">{f.summary}</p>}
          <div className="inv-cols">
            {(["confirmed", "ruledOut", "open"] as const).map((k) => (
              <section key={k} className={`inv-col ${k}`}>
                <h3>{s.columns[k]}</h3>
                <Points points={f[k]} empty={s.nothing} />
              </section>
            ))}
          </div>
        </>
      ) : (
        <p className="inv-sum">
          {f.summary} <span className="mut2">{s.legacy}</span>
        </p>
      )}
      {x.structured && <ReportCode f={f} />}
      {x.proposals.length > 0 && (
        <section className="inv-next">
          <h3>{s.proposals}</h3>
          <AdviceAsOf x={x} />
          <ol>
            {x.proposals.map((p, i) => (
              <li key={i}>
                <b>{p.title}</b>
                <small>{p.rationale}</small>
                {p.command && <code>{p.command}</code>}
              </li>
            ))}
          </ol>
        </section>
      )}
      <InvestigationSteps steps={x.steps} />
      <Requester x={x} />
      <p className="inv-meta">{fill(s.meta, { time: shortDateTime(x.startedAt, now), d: delayLabel(x.durationMs / 1000, t.ui.incidents.chain.delay), model: x.model })}</p>
      <InvestigationHistory history={x.history} />
      <div className="row wrap">
        <FreshInvestigateButton id={id} />
        <ReinvestigateButton id={id} maxLength={x.noteMaxLength} initialNote={x.lastFailure?.note} />
      </div>
      <p className="xs mut2">{s.reinvestigateDiff}</p>
    </div>
  );
}

/** 建议是什么时候写的；事件之后已恢复、关闭或又开始新的一轮时，写明现在可能不再适用（码与时刻由后端给） */
export function AdviceAsOf({ x }: { x: IncidentInvestigation }) {
  const { t } = useI18n();
  const now = useNow(60_000);
  const texts = t.ui.incidents.investigation.advice;
  const format = (iso: string) => shortDateTime(iso, now);
  const note = adviceNote(x, texts, format);
  return note ? (
    <p className="sm warn" role="status">
      {note}
    </p>
  ) : (
    <p className="xs mut2">{adviceWrittenAt(x, texts, format)}</p>
  );
}

/** 同一组里不是代表的这一起：没有自动调查，写明调查在代表那一起（可点）；其余为 null */
function GroupedNote({ coGroup }: { coGroup: IncidentCoGroup | null }) {
  const { t } = useI18n();
  if (!coGroup || coGroup.representative) return null;
  const lines = coGroupLines(coGroup, t.ui.incidents.coGroup, t.ui.insight.span);
  return (
    <span className="mut2">
      {lines.head} <UiLink href={paths.incident(coGroup.id)}>{lines.representative?.name ?? coGroup.id}</UiLink>
    </span>
  );
}

export function InvestigationCard({ id, subject, coGroup }: { id: string; subject: string; coGroup: IncidentCoGroup | null }) {
  const { t } = useI18n();
  const s = t.ui.incidents.investigation;
  const can = useCan();
  const ready = useSessionReady();
  const allowed = can("ai.analyze");
  const query = useQuery(investigationQuery(id, ready && allowed));
  const start = useMutation(triggerAnalysisMutation(id));
  const now = useNow(60_000);
  return (
    <Card
      id={INVESTIGATION_ANCHOR}
      title={s.title}
      aside={
        <AskButton onClick={() => setAskDraft(fill(s.followUpQ, { id, subject }))}>{s.followUp}</AskButton>
      }
      className="c12"
    >
      {!allowed ? (
        <div className="card-bd">
          <Locked need="ai.analyze" />
        </div>
      ) : (
        <QueryBlock query={query}>
          {(x) => {
            switch (x.status) {
              case "done":
                return <Findings x={x} id={id} />;
              case "running":
                return (
                  <div className="card-bd">
                    <p className="mut2">{fill(s.running, { time: shortDateTime(x.startedAt, now) })}</p>
                    {x.note && <p className="xs mut2">{fill(s.runningNote, { note: x.note })}</p>}
                    <InvestigationSteps steps={x.steps} open />
                    <InvestigationHistory history={x.history} />
                  </div>
                );
              default:
                return (
                  <div className="card-bd">
                    <div className="row wrap">
                      {x.status !== "failed" && coGroup && !coGroup.representative ? (
                        <GroupedNote coGroup={coGroup} />
                      ) : (
                        <span className="mut2">
                          {x.status === "failed"
                            ? fill(s.failed, { reason: investigationFailureReason(x, s, (code) => aiCodeMessage(code, t.aiops.ai)) })
                            : x.budgetSkip
                              ? fill(s.noneBudget, { reason: budgetSkipText(x.budgetSkip, t.aiops.detail, t.ui.ai.roles, (iso) => shortDateTime(iso, now)) })
                              : s.none}
                        </span>
                      )}
                      <Btn small variant="primary" icon="spark" onClick={() => start.mutate(undefined, { onError: () => toast.error(s.startFailed) })} disabled={start.isPending}>
                        {x.status === "failed" ? s.retry : s.start}
                      </Btn>
                      {x.status === "failed" && <ReinvestigateButton id={id} maxLength={x.noteMaxLength} />}
                    </div>
                    {x.status === "failed" && <Requester x={x} />}
                    {x.status === "failed" && <InvestigationSteps steps={x.steps} open />}
                    {x.status === "failed" && <RejectedPoints points={x.rejections} open />}
                    <InvestigationHistory history={x.history} />
                  </div>
                );
            }
          }}
        </QueryBlock>
      )}
    </Card>
  );
}
