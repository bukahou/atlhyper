"use client";

/** 预先批准一个邮箱。加好之后，库里已经有用这个邮箱的人时写明对他意味着什么，配置挡着他时写明进不来，看过再关 */
import { useState } from "react";
import type { PreapprovalAdded } from "@/queries/admissions";
import { admissionFailure } from "@/lib/admission-input";
import { emailValidator } from "@/lib/email";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Btn } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { LevelField } from "./ApproveModal";

export interface PreapproveDraft {
  email: string;
  role: number;
}

interface Props {
  initial: PreapproveDraft;
  roles: number[];
  pending: boolean;
  /** 上一次没加成的原因 */
  error: unknown;
  /** 加好了，而有话要说 */
  added: PreapprovalAdded | null;
  onAdd: (draft: PreapproveDraft) => void;
  onClose: () => void;
}

export function PreapproveModal({ initial, roles, pending, error, added, onAdd, onClose }: Props) {
  const { t } = useI18n();
  const p = t.ui.members.preapproved;
  const [draft, setDraft] = useState(initial);
  const [touched, setTouched] = useState(false);
  const invalid = !emailValidator(draft.email.trim());
  const failure = error ? admissionFailure(error) : null;
  const submit = () => {
    setTouched(true);
    if (!invalid) onAdd({ ...draft, email: draft.email.trim() });
  };
  if (added) {
    return (
      <Modal title={p.added} onClose={onClose} footer={<Btn variant="primary" onClick={onClose}>{t.ui.common.close}</Btn>}>
        {added.outsideAllowList && <Note tone="warn" icon="alert">{p.outsideAllowList}</Note>}
        {added.effect !== "newcomer" && (
          <Note tone={added.effect === "waiting" ? undefined : "warn"} icon={added.effect === "waiting" ? "check" : "alert"}>{fill(p.effects[added.effect], { name: added.name })}</Note>
        )}
      </Modal>
    );
  }
  return (
    <Modal title={p.addTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={p.add} pending={pending} />}>
      <Field label={t.ui.members.email} hint={p.emailHint}>
        <input className="input" type="email" autoComplete="off" value={draft.email} onChange={(e) => setDraft({ ...draft, email: e.target.value })} />
      </Field>
      <LevelField role={draft.role} roles={roles} onChange={(role) => setDraft({ ...draft, role })} />
      <p className="sm mut">{p.addBody}</p>
      <p className="sm mut">{t.ui.common.auditNote}</p>
      {touched && invalid ? <Note tone="crit">{p.failures.emailInvalid}</Note> : failure && <Note tone="crit">{fill(p.failures[failure.kind], { name: failure.name })}</Note>}
    </Modal>
  );
}
