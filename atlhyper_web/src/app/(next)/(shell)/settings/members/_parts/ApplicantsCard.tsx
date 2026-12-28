"use client";

/**
 * 待批准：第一次用外部账号登录的人。名字是他自己在那边填的，邮箱写明那边说验证过没有 —— 批不批准主要看它。
 * 没通过的列在下面，不混进成员里；没有人在等时写明没有，不藏掉这一栏。
 */
import type { ReactNode } from "react";
import type { Admissions, ApplicantView } from "@/queries/admissions";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { ago } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn } from "@/ui/primitives/basic";
import { Card, CardBody } from "@/ui/primitives/layout";
import { LockedAction } from "@/ui/states/Locked";

export interface ApplicantHandlers {
  onApprove: (a: ApplicantView, seen: "waiting" | "rejected") => void;
  onReject: (a: ApplicantView) => void;
  onDelete: (a: ApplicantView) => void;
}

export function ApplicantsCard({ admissions, real, onApprove, onReject, onDelete }: { admissions: Admissions; real: boolean } & ApplicantHandlers) {
  const { t } = useI18n();
  const a = t.ui.members.admissions;
  const { waiting, rejected, maxWaiting, expiresInDays } = admissions;
  const act = (text: string, onClick: () => void, variant: "" | "primary" | "ghost" = "") =>
    real ? <Btn small variant={variant} onClick={onClick}>{text}</Btn> : <LockedAction need="user.manage">{text}</LockedAction>;
  return (
    <Card title={a.title} aside={<span>{fill(a.aside, { days: expiresInDays, max: maxWaiting })}</span>}>
      {waiting.length === 0 ? (
        <CardBody><p className="sm mut">{a.none}</p></CardBody>
      ) : (
        <People
          label={a.title}
          people={waiting}
          ops={(p) => <>{act(a.approve, () => onApprove(p, "waiting"), "primary")}{act(a.reject, () => onReject(p))}</>}
        />
      )}
      {rejected.length > 0 && (
        <>
          <CardBody><p className="sm mut">{a.rejectedIntro}</p></CardBody>
          <People
            label={a.rejectedTitle}
            people={rejected}
            ops={(p) => <>{act(a.approveAfterAll, () => onApprove(p, "rejected"))}{act(t.ui.common.delete, () => onDelete(p), "ghost")}</>}
          />
        </>
      )}
    </Card>
  );
}

function People({ label, people, ops }: { label: string; people: ApplicantView[]; ops: (p: ApplicantView) => ReactNode }) {
  const { t } = useI18n();
  const a = t.ui.members.admissions;
  const now = useNow(60_000);
  return (
    <ul className="arrivals" aria-label={label}>
      {people.map((p) => (
        <li key={p.id}>
          <span className="two"><b>{p.name}</b><small>{a.selfNamed}</small></span>
          <span className="two">
            <span>{p.email || a.noEmail}</span>
            {p.email && <small className={p.emailVerified ? undefined : "unsure"}>{fill(p.emailVerified ? a.emailVerified : a.emailUnverified, { upstream: p.upstream })}</small>}
          </span>
          <span className="two">
            <small>{fill(a.applied, { time: ago(p.appliedAt, now, t.ui.time.ago) })}</small>
            <small>{fill(a.lastCame, { time: ago(p.lastAttemptAt, now, t.ui.time.ago) })}</small>
          </span>
          <span className="row wrap ops">{ops(p)}</span>
        </li>
      ))}
    </ul>
  );
}
