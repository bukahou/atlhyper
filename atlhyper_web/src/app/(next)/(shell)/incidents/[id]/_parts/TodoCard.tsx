"use client";

/**
 * 「怎么办」：逐条，最要紧的在前。有方案在等批准的排第一（方案本身在下面通栏）；调查给的建议带命令可复制；
 * 有改代码的建议时指到下面那几行；一直没回到原来水平的可以认作新的平时；没查清的可以补充说明再查一次
 */
import type { ReactNode } from "react";
import { toast } from "sonner";
import type { IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import type { ActionPlan } from "@/api/plans";
import { useI18n } from "@/i18n/context";
import { adviceNote, adviceWrittenAt } from "@/lib/incident/advice";
import type { MainKind } from "@/lib/incident/page";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";
import { Btn } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { NewUsualItem } from "./NewUsualItem";
import { ReinvestigateButton } from "./ReinvestigateButton";

export const PLANS_ANCHOR = "incident-plans";
export const CODE_ANCHOR = "incident-code";

interface Props {
  x: IncidentDetail;
  kind: MainKind;
  investigation: IncidentInvestigation | undefined;
  plans: ActionPlan[];
  now: Date;
}

export function TodoCard({ x, kind, investigation, plans, now }: Props) {
  const { t } = useI18n();
  const c = t.ui.glance.todo;
  const waiting = plans.filter((p) => p.status === "proposed");
  const proposals = investigation?.proposals ?? [];
  const fix = investigation?.findings.codeFixes?.[0];
  const unclear = investigation?.conclusion === "unclear" || investigation?.conclusion === "partial";
  const items: ReactNode[] = [];
  if (waiting.length > 0) {
    items.push(
      <Item key="plans" title={waiting.length > 1 ? fill(c.plansWaiting, { n: waiting.length }) : c.planWaiting} body={waiting[0].title}>
        <Btn small variant="primary" href={`#${PLANS_ANCHOR}`}>{c.seePlan}</Btn>
      </Item>,
    );
  }
  for (const p of proposals) {
    if (waiting.some((w) => w.title === p.title)) continue; // 已经建成方案、在等批准的只说一遍
    items.push(<Item key={p.title} title={p.title} body={p.rationale}>{p.command && <Command text={p.command} />}</Item>);
  }
  if (fix) items.push(<Item key="code" title={fix.title} body={fix.rationale}><Btn small href={`#${CODE_ANCHOR}`}>{c.seeCode}</Btn></Item>);
  if (x.newUsual) items.push(<li key="usual"><div><NewUsualItem x={x} now={now} /></div></li>);
  if (unclear && investigation) {
    items.push(
      <Item key="again" title={t.ui.incidentPage.main.rerunLead}>
        <ReinvestigateButton id={x.id} maxLength={investigation.noteMaxLength} initialNote={investigation.lastFailure?.note} />
      </Item>,
    );
  }
  return (
    <Card title={c.title} className="c4 g-todo-card">
      <div className="card-bd">
        {investigation && proposals.length > 0 && <AdviceAsOf x={investigation} now={now} />}
        {items.length > 0 ? <ol className="g-todo">{items}</ol> : <p className="mut2 sm">{kind === "locked" ? c.locked : investigation ? c.none : c.pending}</p>}
      </div>
    </Card>
  );
}

function Item({ title, body, children }: { title: string; body?: string; children?: ReactNode }) {
  return (
    <li>
      <div>
        <b>{title}</b>
        {body && body !== title && <p>{body}</p>}
        {children}
      </div>
    </li>
  );
}

function Command({ text }: { text: string }) {
  const { t } = useI18n();
  const c = t.ui.glance.todo;
  const copy = () => navigator.clipboard.writeText(text).then(() => toast.success(c.copied), () => toast.error(c.copyFailed));
  return (
    <>
      <code>{text}</code>
      <Btn small onClick={copy}>{c.copy}</Btn>
    </>
  );
}

/** 建议是什么时候写的；事件之后已恢复、关闭或又开始新的一轮时，写明现在可能不再适用（码与时刻由后端给） */
function AdviceAsOf({ x, now }: { x: IncidentInvestigation; now: Date }) {
  const { t } = useI18n();
  const texts = t.ui.incidents.investigation.advice;
  const format = (iso: string) => shortDateTime(iso, now);
  const note = adviceNote(x, texts, format);
  return note ? <p className="sm warn g-asof" role="status">{note}</p> : <p className="xs mut2 g-asof">{adviceWrittenAt(x, texts, format)}</p>;
}
