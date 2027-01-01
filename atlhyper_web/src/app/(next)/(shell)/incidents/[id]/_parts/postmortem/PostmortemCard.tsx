"use client";

/**
 * 复盘：四个时间（后端算）、正文、后续要做的；起草中显示进度，起草失败写原因。
 * 草稿之后又有了新的调查、又复发了时写明按几点的情况写的；有人改过的稿重新起草先确认（不自动重新起草）。
 * 看与改要 incident.manage（没有时上锁）；起草要 ai.analyze。已确认的只读，可导出 Markdown。
 */
import { useState } from "react";
import Link from "next/link";
import { useMutation, useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { toast } from "sonner";
import type { Postmortem, PostmortemAction } from "@/api/postmortem";
import { useI18n } from "@/i18n/context";
import { useCan } from "@/hooks/useCan";
import { aiCodeMessage } from "@/lib/ai/ai-error";
import { coGroupPostmortemText } from "@/lib/incident/cogroup";
import { skippedNoteText } from "@/lib/incident/postmortem-skip";
import { postmortemActionMutation, postmortemQuery } from "@/queries/postmortem";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { durationLabel } from "@/lib/incident/format";
import { postmortemMarkdown } from "@/ui/incidents/postmortem-md";
import { paths } from "@/lib/paths";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import type { Tone } from "@/types/tone";
import { Btn, Tag, UiLink } from "@/ui/primitives/basic";
import { Locked, LockedAction } from "@/ui/states/Locked";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { PostmortemEditor } from "./PostmortemEditor";
import { Fold } from "../Fold";

export const POSTMORTEM_ANCHOR = "incident-postmortem";

const STATUS_TONE: Record<string, Tone> = { none: "warn", draft: "acc", confirmed: "ok", skipped: "" };
const TIMES = ["detect", "notify", "ack", "recover"] as const;
const FIELD = { detect: "detectSeconds", notify: "notifySeconds", ack: "ackSeconds", recover: "recoverSeconds" } as const;

export interface PostmortemIncident {
  id: string;
  /** 主体在页面上的叫法 */
  shownName: string;
  severityLabel: string;
  startedAt: string;
  /** 现在按计划内的中断算：不需要复盘 */
  planned: boolean;
}

export function PostmortemCard({ incident }: { incident: PostmortemIncident }) {
  const { t } = useI18n();
  const s = t.ui.incidents.postmortem;
  const can = useCan();
  const manage = can("incident.manage");
  const query = useQuery(postmortemQuery(incident.id, manage));
  return (
    <Fold id={POSTMORTEM_ANCHOR} title={s.title} aside={query.data ? <Tag tone={STATUS_TONE[query.data.status] ?? ""}>{s.status[query.data.status]}</Tag> : <span>{query.isError ? t.ui.states.loadFailed : s.aside}</span>}>
      {manage ? <QueryBlock query={query}>{(p) => <PostmortemBody p={p} incident={incident} />}</QueryBlock> : <Locked need="incident.manage" />}
    </Fold>
  );
}

function PostmortemBody({ p, incident }: { p: Postmortem; incident: PostmortemIncident }) {
  const { t } = useI18n();
  const s = t.ui.incidents.postmortem;
  const can = useCan();
  const act = useMutation(postmortemActionMutation());
  const [editing, setEditing] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [redrafting, setRedrafting] = useState(false);
  const duration = (sec: number) => durationLabel(sec, t.ui.incidents.duration);

  if (!p.ready) return <div className="card-bd mut">{incident.planned ? t.ui.expected.postmortemNotReady : p.required ? s.notReadyRequired : s.notReadyOptional}</div>;

  const run = (action: PostmortemAction, done: string, replaceEdited = false) =>
    act.mutate(
      { id: p.incidentId, action, replaceEdited },
      {
        onSuccess: () => {
          toast(done);
          setConfirming(false);
          setRedrafting(false);
        },
        onError: (e) => {
          const code = isAxiosError(e) ? e.response?.data?.code : undefined;
          toast.error((typeof code === "string" && s.errors[code]) || (code ? aiCodeMessage(code, t.aiops.ai) : s.failed));
        },
      },
    );
  const exportMd = () => {
    const md = postmortemMarkdown(p, { subject: incident.shownName, severity: incident.severityLabel, started: shortDateTime(incident.startedAt, new Date()), duration, stamp: (iso) => shortDateTime(iso, new Date()) }, s);
    const url = URL.createObjectURL(new Blob([md], { type: "text/markdown;charset=utf-8" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `postmortem-${p.incidentId}.md`;
    a.click();
    URL.revokeObjectURL(url);
  };
  const stale =
    p.draftStale && p.draftedBy
      ? fill(s.draftStale, { time: shortDateTime(p.draftedBy.evidenceAt, new Date()), why: p.draftStaleBy.map((k) => s.draftStaleBy[k]).join(t.ui.join.list) })
      : "";
  const confirmed = p.status === "confirmed";
  const hasContent = p.status === "draft" || confirmed;

  return (
    <div className="pm">
      {p.linkedTo && (
        <p className="pm-note">
          {t.aiops.grouping.postmortemAtRoot} <UiLink href={paths.incident(p.linkedTo)}>{t.aiops.grouping.viewRoot}</UiLink>
        </p>
      )}
      {p.groupedWith && (
        <p className="pm-note">
          {coGroupPostmortemText(p.groupKind, t.ui.incidents.coGroup)} <UiLink href={paths.incident(p.groupedWith)}>{t.ui.incidents.coGroup.view}</UiLink>
        </p>
      )}
      <div className="pm-times">
        {TIMES.map((k) => {
          const v = p.times[FIELD[k]];
          return (
            <div key={k} className="pm-time">
              <span className="mut2">{s.times[k]}</span>
              <b className="num">{v == null ? s.unknown : duration(v)}</b>
              <small className="mut2">{k === "recover" && p.times.lostClosedAt ? fill(s.recoverLost, { at: shortDateTime(p.times.lostClosedAt, new Date()) }) : s.timesHint[k]}</small>
            </div>
          );
        })}
      </div>
      {p.drafting && <p className="pm-note">{s.drafting}</p>}
      {!p.drafting && stale && <p className="pm-note warn" role="status">{stale}</p>}
      {!p.drafting && p.draftError && <p className="pm-note crit">{fill(s.draftFailed, { reason: aiCodeMessage(p.draftError, t.aiops.ai) })}</p>}
      {editing ? (
        <PostmortemEditor p={p} onDone={() => setEditing(false)} />
      ) : p.status === "skipped" ? (
        <p className="mut">{skippedNoteText(p, s, t.ui.insight.span)}</p>
      ) : !hasContent ? (
        <p className="mut">{s.empty}</p>
      ) : (
        <PostmortemContent p={p} />
      )}
      <p className="sm mut2">
        {[p.draftedBy && fill(s.draftedBy, { model: p.draftedBy.model, time: shortDateTime(p.draftedBy.at, new Date()) }), confirmed && fill(s.confirmedBy, { name: p.confirmedBy, time: shortDateTime(p.confirmedAt, new Date()) })]
          .filter(Boolean)
          .join(" · ")}
      </p>
      {!editing && (
        <span className="row wrap end">
          {hasContent && <Btn small onClick={exportMd}>{s.export}</Btn>}
          {!confirmed && <Btn small onClick={() => setEditing(true)}>{s.edit}</Btn>}
          {!confirmed &&
            (can("ai.analyze") ? (
              <Btn small disabled={p.drafting || act.isPending} onClick={() => (p.edited ? setRedrafting(true) : run("draft", s.draftingToast))}>{hasContent ? s.redraft : s.draft}</Btn>
            ) : (
              <LockedAction need="ai.analyze">{s.draft}</LockedAction>
            ))}
          {!confirmed && p.status !== "skipped" && <Btn small disabled={act.isPending} onClick={() => run("skip", s.skippedToast)}>{s.skip}</Btn>}
          {p.status === "draft" && <Btn small variant="primary" disabled={act.isPending || p.drafting} onClick={() => setConfirming(true)}>{s.confirm}</Btn>}
        </span>
      )}
      {confirming && (
        <ConfirmModal title={s.confirmTitle} confirm={s.confirm} pending={act.isPending} onClose={() => setConfirming(false)} onConfirm={() => run("confirm", s.confirmedToast)}>
          {stale && <p className="sm warn">{stale}</p>}
          <p className="sm mut">{s.confirmBody}</p>
        </ConfirmModal>
      )}
      {redrafting && (
        <ConfirmModal title={s.redraftTitle} confirm={s.redraft} pending={act.isPending} onClose={() => setRedrafting(false)} onConfirm={() => run("draft", s.draftingToast, true)}>
          <p className="sm mut">{s.redraftBody}</p>
        </ConfirmModal>
      )}
    </div>
  );
}

function PostmortemContent({ p }: { p: Postmortem }) {
  const { t } = useI18n();
  const s = t.ui.incidents.postmortem;
  return (
    <div className="pm-body">
      {(["summary", "impact", "rootCause", "recovery"] as const).map((k) => (
        <section key={k}>
          <h3>{s.sections[k]}</h3>
          <p>{p.sections[k] || <span className="mut2">{s.nothing}</span>}</p>
        </section>
      ))}
      <section>
        <h3>{s.sections.improvements}</h3>
        {p.sections.improvements.length ? <ul>{p.sections.improvements.map((x, i) => <li key={i}>{x}</li>)}</ul> : <p className="mut2">{s.nothing}</p>}
      </section>
      <section>
        <h3>{s.actionItems}</h3>
        {p.actionItems.length ? (
          <ol className="pm-items">
            {p.actionItems.map((it, i) => (
              <li key={i}>
                <span>{it.text}</span>
                <em className={it.ownerName ? "" : "mut2"}>{it.ownerName || s.noOwner}</em>
                {it.link?.kind === "alert_condition" && <Link className="sm" href={paths.notify("cond")}>{s.toCondition}</Link>}
              </li>
            ))}
          </ol>
        ) : (
          <p className="mut2">{s.nothing}</p>
        )}
      </section>
    </div>
  );
}
