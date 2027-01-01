"use client";

/**
 * 事件逐件列：什么时候、出了什么事、为什么、坏了多久、多严重。点一行打开那一件。
 * 归在同一个源头下、同时发生的合成一行，点开看里面几处；计划内的中断同一个来源收成一行，点了只列计划内的。
 * 还没好的有人认领时写谁在处理，没人认领的写通知发出去多久了。手机上每件一块。
 */
import { subjectRef } from "@/ui/identity/subject-ref";
import { EnvGroupTag } from "@/ui/identity/EnvGroupTag";
import { ObjectTile } from "@/ui/identity/ObjectTile";
import { useState } from "react";
import type { Incident } from "@/api/aiops";
import type { PlannedRepeat } from "@/api/incident-list";
import { useI18n } from "@/i18n/context";
import { causeText, foldMembers, plannedRow, repeatText, rowText, whenText } from "@/lib/incident/list-row";
import { useNow } from "@/ui/hooks/useNow";
import { fill } from "@/lib/format/template";
import { useWhatTexts } from "@/ui/incidents/useWhat";
import { durationLabel, incidentStateText, isActive, isPlanned, SEVERITY_TONE, severityStrong } from "@/lib/incident/format";
import { Tag, UiLink } from "@/ui/primitives/basic";
import { paths } from "@/lib/paths";

interface Props {
  incidents: Incident[];
  /** 「反复出现」看多少天（行上带 repeat 时写） */
  repeatedDays: number;
  label: string;
  causesHidden: boolean;
  /** 收成一行的计划内中断（只在「全部」里给） */
  planned?: { rows: PlannedRepeat[]; days: number; onOpen: () => void };
}

export function IncidentList({ incidents, repeatedDays, label, causesHidden, planned }: Props) {
  const { t } = useI18n();
  const c = t.ui.incidentList;
  return (
    <div role="table" aria-label={label} className="g-evs">
      <div role="row" className="g-ev hd">
        {[c.col.when, c.col.what, c.col.why, c.col.lasted, c.col.severity].map((h) => <span role="columnheader" key={h}>{h}</span>)}
      </div>
      {incidents.map((x) => <IncidentRow key={x.id} x={x} repeatedDays={repeatedDays} causesHidden={causesHidden} />)}
      {planned?.rows.map((p) => <PlannedRow key={p.incidentId} p={p} days={planned.days} onOpen={planned.onOpen} />)}
    </div>
  );
}

function IncidentRow({ x, repeatedDays, causesHidden }: { x: Incident; repeatedDays: number; causesHidden: boolean }) {
  const { t } = useI18n();
  const c = t.ui.incidentList;
  const s = t.ui.incidents;
  const texts = useWhatTexts();
  const now = useNow(60_000);
  const [open, setOpen] = useState(false);
  const live = isActive(x.state);
  const plan = isPlanned(x);
  const row = rowText(x, live, texts);
  const cause = causeText(x, causesHidden, plan, c);
  const members = foldMembers(x, texts, c, s.duration);
  const lasted = durationLabel(x.activeSeconds, s.duration);
  const again = x.recurrence > 0 ? fill(c.again, { n: x.recurrence, at: whenText(x.lastActiveAt, now, c) }) : "";
  const notes = [repeatText(x.repeat, repeatedDays, c, (iso) => whenText(iso, now, c)), ...row.notes, again].filter(Boolean);
  return (
    <>
      <div role="row" className={`g-ev${live && !plan ? " still" : ""}`}>
        <time role="cell" dateTime={x.startedAt}>{whenText(x.startedAt, now, c)}</time>
        <div role="cell" className="what">
          <div className="what-line">
            <ObjectTile {...subjectRef(x)} />
            <UiLink href={paths.incident(x.id)} title={[s.subjectType[x.subjectType] ?? x.subjectType, x.subjectNamespace].filter(Boolean).join(" · ")}>{row.title}</UiLink>
            <EnvGroupTag group={x.envGroup} />
          </div>
          {notes.length > 0 && <small>{notes.join(" · ")}</small>}
          {live && !plan && <OwnerNote x={x} />}
          {x.plansToVerify > 0 && <small className="hot">{fill(s.plans.verify.shortCount, { n: x.plansToVerify })}</small>}
          {members.length > 0 && (
            <button type="button" className="ed-link" aria-expanded={open} onClick={() => setOpen((v) => !v)}>
              {open ? c.foldClose : fill(c.fold, { n: members.length })} {open ? "▴" : "▾"}
            </button>
          )}
        </div>
        <div role="cell" className={`cause${cause.dim ? " none" : ""}`}>
          <span className="clip" title={cause.text}>{cause.text}</span>
          {cause.gap && <small>{cause.gap}</small>}
        </div>
        <span role="cell" className="lasted">{x.endUnknown ? s.table.endUnknown : live ? fill(c.still, { d: lasted }) : lasted}</span>
        <span role="cell" className="state"><StateTag x={x} live={live} planned={plan} /></span>
      </div>
      {open && (
        <div role="row" className="g-ev-sub">
          <ul role="cell">
            {members.map((m) => (
              <li key={m.id}>
                <UiLink href={paths.incident(m.id)}>{m.who}</UiLink>
                <span>{m.what}</span>
                <small>{m.when}</small>
              </li>
            ))}
          </ul>
        </div>
      )}
    </>
  );
}

/** 谁在处理；没人认领的写通知发出去多久了 */
function OwnerNote({ x }: { x: Incident }) {
  const { t } = useI18n();
  const c = t.ui.incidentList;
  const name = x.owner?.name || t.ui.incidents.owner.someone;
  if (x.owner) return <small>{fill(x.owner.awaiting ? c.assigned : c.owner, { name })}</small>;
  return x.waitingSeconds != null ? <small className="hot">{fill(c.waiting, { d: durationLabel(x.waitingSeconds, t.ui.incidents.duration) })}</small> : null;
}

function StateTag({ x, live, planned }: { x: Incident; live: boolean; planned: boolean }) {
  const { t } = useI18n();
  const s = t.ui.incidents;
  if (planned) return <Tag tone="acc">{t.ui.expected.tag}</Tag>;
  if (live) return x.clearing ? <Tag tone="warn">{s.stateClearing}</Tag> : <Tag tone="crit" strong>{t.ui.incidentList.stillOne}</Tag>;
  // 好了的写严重度；不是正常恢复的（失联关闭、当作新的平时、还在观察）另写一行
  const note = x.closeReason === "stale" || x.closeReason === "new_usual" || x.state === "recovery" ? incidentStateText(x, s, t.ui.incidentPage.newUsual.inList.state) : "";
  return (
    <>
      <Tag tone={SEVERITY_TONE[x.severity] ?? ""} strong={severityStrong(x.severity)}>{s.severity[x.severity] ?? x.severity}</Tag>
      {note && <small>{note}</small>}
    </>
  );
}

function PlannedRow({ p, days, onOpen }: { p: PlannedRepeat; days: number; onOpen: () => void }) {
  const { t } = useI18n();
  const c = t.ui.incidentList;
  const now = useNow(60_000);
  const row = plannedRow(p, days, c, t.ui.incidents.duration, (iso) => whenText(iso, now, c));
  return (
    <div role="row" className="g-ev">
      <time role="cell">{row.when}</time>
      <div role="cell" className="what">
        <button type="button" className="g-ev-go" onClick={onOpen}>{row.title}</button>
        <small>{row.note}</small>
      </div>
      <div role="cell" className="cause none">{c.cause.planned}</div>
      <span role="cell" className="lasted">{row.lasted}</span>
      <span role="cell" className="state"><Tag tone="acc">{t.ui.expected.tag}</Tag></span>
    </div>
  );
}
