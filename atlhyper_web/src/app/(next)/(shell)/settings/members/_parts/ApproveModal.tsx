"use client";

/** 批准一个人：再看一眼是谁，选等级 */
import { useState } from "react";
import type { ApplicantView } from "@/queries/admissions";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { Field, Kv, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

export function ApproveModal({ applicant: a, role: initial, roles, pending, onApprove, onClose }: { applicant: ApplicantView; role: number; roles: number[]; pending: boolean; onApprove: (role: number) => void; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.members;
  const s = m.admissions;
  const [role, setRole] = useState(initial);
  return (
    <Modal title={fill(s.approveTitle, { name: a.name })} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={() => onApprove(role)} confirm={s.approve} pending={pending} />}>
      <Kv rows={[[m.email, a.email || s.noEmail]]} />
      {!a.emailVerified && <Note tone="warn" icon="alert">{fill(s.unverifiedWarning, { upstream: a.upstream })}</Note>}
      <LevelField role={role} roles={roles} onChange={setRole} />
      <p className="sm mut">{s.approveBody}</p>
      <p className="sm mut">{t.ui.common.auditNote}</p>
    </Modal>
  );
}

/** 给几级：每一级是什么写在旁边 */
export function LevelField({ role, roles, onChange }: { role: number; roles: number[]; onChange: (role: number) => void }) {
  const { t } = useI18n();
  const m = t.ui.members;
  const names = t.ui.levels.names as Record<number, string>;
  const what: Record<number, string> = { 1: t.roles.viewerDescription, 2: t.roles.operatorDescription, 3: t.roles.adminDescription };
  return (
    <Field label={m.level} hint={what[role]}>
      <select className="input" value={role} onChange={(e) => onChange(Number(e.target.value))}>
        {roles.map((l) => <option key={l} value={l}>{`${l} · ${names[l]}`}</option>)}
      </select>
    </Field>
  );
}
