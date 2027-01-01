"use client";

/**
 * 「怎么办」：逐条，最要紧的在前。调查给的建议带命令可复制；有改代码的建议时指到下面那几行；一直没回到原来水平的可以认作新的平时。
 * 在等人的方案在它上面单独一块（PlansCard）；没查清的，补充说明再查一次在「为什么」里。一条都没有时不出现
 */
import type { ReactNode } from "react";
import { toast } from "sonner";
import type { IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import { useI18n } from "@/i18n/context";
import { adviceNote, adviceWrittenAt } from "@/lib/incident/advice";
import type { Todo } from "@/lib/incident/todo";
import { shortDateTime } from "@/lib/format/time";
import { Btn } from "@/ui/primitives/basic";
import { Card } from "@/ui/primitives/layout";
import { NewUsualItem } from "./NewUsualItem";

export const CODE_ANCHOR = "incident-code";

export function TodoCard({ x, todo, investigation, now }: { x: IncidentDetail; todo: Todo; investigation: IncidentInvestigation | undefined; now: Date }) {
  const { t } = useI18n();
  const c = t.ui.glance.todo;
  if (todo.empty) return null;
  const items: ReactNode[] = todo.proposals.map((p) => <Item key={p.title} title={p.title} body={p.rationale}>{p.command && <Command text={p.command} />}</Item>);
  if (todo.fix) items.push(<Item key="code" title={todo.fix.title} body={todo.fix.rationale}><Btn small href={`#${CODE_ANCHOR}`}>{c.seeCode}</Btn></Item>);
  if (todo.newUsual) items.push(<li key="usual"><div><NewUsualItem x={x} now={now} /></div></li>);
  return (
    <Card title={c.title} className="g-todo-card">
      <div className="card-bd">
        {investigation && todo.proposals.length > 0 && <AdviceAsOf x={investigation} now={now} />}
        <ol className="g-todo">{items}</ol>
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
