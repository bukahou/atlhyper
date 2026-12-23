"use client";

import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { registerUserMutation } from "@/queries/admin";
import { newUserBody, newUserProblems, userRuleProblem, userWriteFailure, type NewUserDraft } from "@/lib/user-input";
import { fill } from "@/ui/format/template";
import { UserRole } from "@/types/auth";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

export function NewUserModal({ levels, onClose }: { levels: number[]; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.members;
  const names = t.ui.levels.names as Record<number, string>;
  const [draft, setDraft] = useState<NewUserDraft>({ username: "", password: "", displayName: "", email: "", role: UserRole.MEMBER });
  const [touched, setTouched] = useState(false);
  const register = useMutation(registerUserMutation());
  const problems = newUserProblems(draft);
  // 账号与密码的规则只在后端：不合格时照它给的原因与参数说
  const rule = register.isError ? userRuleProblem(register.error) : null;
  const ruleText = rule ? (m.rules[rule.field]?.[rule.problem] ?? null) : null;
  const submit = () => {
    setTouched(true);
    if (problems.length > 0) return;
    register.mutate(newUserBody(draft), {
      onSuccess: () => {
        toast(m.userCreated);
        onClose();
      },
      onError: (e) => {
        if (userRuleProblem(e)) return; // 显示在表单里
        const f = userWriteFailure(e);
        toast(`${t.ui.common.failedPrefix}${f === "conflict" ? m.failures.conflictCreate : m.failures[f]}`);
      },
    });
  };
  return (
    <Modal title={m.newUserTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.create} pending={register.isPending} />}>
      <div className="pform">
        <Field label={m.username}>
          <input className="input mono" autoComplete="off" value={draft.username} onChange={(e) => setDraft({ ...draft, username: e.target.value })} />
        </Field>
        <Field label={m.password}>
          <input className="input" type="password" autoComplete="new-password" value={draft.password} onChange={(e) => setDraft({ ...draft, password: e.target.value })} />
        </Field>
        <Field label={m.displayName} hint={m.optional}>
          <input className="input" value={draft.displayName} onChange={(e) => setDraft({ ...draft, displayName: e.target.value })} />
        </Field>
        <Field label={m.email} hint={m.optional}>
          <input className="input" type="email" value={draft.email} onChange={(e) => setDraft({ ...draft, email: e.target.value })} />
        </Field>
      </div>
      <Field label={m.level} hint={m.levelHint}>
        <select className="input" value={draft.role} onChange={(e) => setDraft({ ...draft, role: Number(e.target.value) })}>
          {levels.map((l) => <option key={l} value={l}>{`${l} · ${names[l]}`}</option>)}
        </select>
      </Field>
      <p className="sm mut">{t.ui.common.auditNote}</p>
      {touched && problems.length > 0 && <Note tone="crit">{problems.map((p) => m.problems[p]).join(t.ui.join.clause)}</Note>}
      {ruleText && <Note tone="crit">{fill(ruleText, (rule?.params ?? {}) as Record<string, string | number>)}</Note>}
    </Modal>
  );
}
