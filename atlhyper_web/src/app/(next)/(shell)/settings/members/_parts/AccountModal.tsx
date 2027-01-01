"use client";

/** 新建 / 编辑服务账号。账号名建好后不能改；等级只能在后端给的范围里选 */
import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ServiceAccountView } from "@/api/service-accounts";
import { useI18n } from "@/i18n/context";
import { createServiceAccountMutation, updateServiceAccountMutation } from "@/queries/service-accounts";
import {
  SERVICE_ACCOUNT_DISPLAY_NAME_MAX_CHARS,
  SERVICE_ACCOUNT_NAME_MAX_LENGTH,
  SERVICE_ACCOUNT_NAME_MIN_LENGTH,
  displayNameProblem,
  serviceAccountFailure,
  serviceAccountNameProblem,
} from "@/lib/members/service-account-input";
import { fill } from "@/lib/format/template";
import { Seg } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

const limits = { min: SERVICE_ACCOUNT_NAME_MIN_LENGTH, max: SERVICE_ACCOUNT_NAME_MAX_LENGTH };

export function AccountModal({ editing, levels, onClose }: { editing: ServiceAccountView | null; levels: number[]; onClose: () => void }) {
  const { t } = useI18n();
  const s = t.serviceAccounts;
  const names = t.ui.levels.names as Record<number, string>;
  const [name, setName] = useState(editing?.name ?? "");
  const [displayName, setDisplayName] = useState(editing?.displayName ?? "");
  const [role, setRole] = useState(editing?.role ?? levels[0] ?? 0);
  const [enabled, setEnabled] = useState(editing?.enabled ?? true);
  const [touched, setTouched] = useState(false);
  const create = useMutation(createServiceAccountMutation());
  const update = useMutation(updateServiceAccountMutation());
  const nameProblem = editing ? null : serviceAccountNameProblem(name);
  const profileProblem = displayNameProblem(displayName);
  const problems = [
    nameProblem && fill(s.errors[nameProblem], limits),
    profileProblem && fill(s.errors[profileProblem], { max: SERVICE_ACCOUNT_DISPLAY_NAME_MAX_CHARS }),
  ].filter(Boolean);
  const submit = () => {
    setTouched(true);
    if (problems.length > 0) return;
    const fail = (op: "create" | "update") => (e: unknown) => toast(`${t.ui.common.failedPrefix}${s.errors[serviceAccountFailure(e, op)]}`);
    if (editing) {
      update.mutate(
        { accountId: editing.id, request: { displayName: displayName.trim(), role, enabled } },
        { onSuccess: () => { toast(s.updatedToast); onClose(); }, onError: fail("update") },
      );
    } else {
      create.mutate(
        { name: name.trim(), role, ...(displayName.trim() ? { displayName: displayName.trim() } : {}) },
        { onSuccess: () => { toast(s.createdToast); onClose(); }, onError: fail("create") },
      );
    }
  };
  return (
    <Modal title={editing ? s.editTitle : s.createTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={editing ? t.ui.common.save : t.ui.common.create} pending={create.isPending || update.isPending} />}>
      <Field label={s.name} hint={editing ? undefined : fill(s.nameHint, limits)}>
        <input className="input mono" value={name} disabled={!!editing} maxLength={SERVICE_ACCOUNT_NAME_MAX_LENGTH} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={s.displayName} hint={fill(s.displayNameHint, { max: SERVICE_ACCOUNT_DISPLAY_NAME_MAX_CHARS })}>
        <input className="input" value={displayName} maxLength={SERVICE_ACCOUNT_DISPLAY_NAME_MAX_CHARS} onChange={(e) => setDisplayName(e.target.value)} />
      </Field>
      <Field label={s.role} hint={s.roleHint}>
        <Seg label={s.role} value={String(role)} onChange={(v) => setRole(Number(v))} options={levels.map((l) => ({ value: String(l), label: `${l} · ${names[l]}` }))} />
      </Field>
      {editing && (
        <Field label={s.enabledLabel} hint={s.enabledHint}>
          <Seg label={s.enabledLabel} value={enabled ? "on" : "off"} onChange={(v) => setEnabled(v === "on")} options={[{ value: "on", label: t.ui.common.enabled }, { value: "off", label: t.ui.common.disabled }]} />
        </Field>
      )}
      <p className="sm mut">{t.ui.common.auditNote}</p>
      {touched && problems.length > 0 && <Note tone="crit">{problems.join(t.ui.join.clause)}</Note>}
    </Modal>
  );
}
