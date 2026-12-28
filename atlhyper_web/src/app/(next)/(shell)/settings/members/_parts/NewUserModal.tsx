"use client";

/** 新建用户：不填密码，建好后给出设定码（由页面换成「只显示一次」的弹窗） */
import { useState } from "react";
import { useI18n } from "@/i18n/context";
import { newUserProblems, userRuleProblem, type NewUserDraft } from "@/lib/user-input";
import { fill } from "@/ui/format/template";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal, ModalActions } from "@/ui/overlays/Modal";

export function NewUserModal({ initial, levels, pending, error, onCreate, onClose }: { initial: NewUserDraft; levels: number[]; pending: boolean; /** 上一次没建成的原因 */ error: unknown; onCreate: (draft: NewUserDraft) => void; onClose: () => void }) {
  const { t } = useI18n();
  const m = t.ui.members;
  const names = t.ui.levels.names as Record<number, string>;
  const [draft, setDraft] = useState<NewUserDraft>(initial);
  const [touched, setTouched] = useState(false);
  const problems = newUserProblems(draft);
  // 账号的规则只在后端：不合格时照它给的原因与参数说
  const rule = userRuleProblem(error);
  const ruleText = rule ? (m.rules[rule.field]?.[rule.problem] ?? null) : null;
  const submit = () => {
    setTouched(true);
    if (problems.length === 0) onCreate(draft);
  };
  return (
    <Modal title={m.newUserTitle} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={t.ui.common.create} pending={pending} />}>
      <div className="pform">
        <Field label={m.username}>
          <input className="input mono" autoComplete="off" value={draft.username} onChange={(e) => setDraft({ ...draft, username: e.target.value })} />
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
      <p className="sm mut">{m.noPasswordHint}</p>
      <p className="sm mut">{t.ui.common.auditNote}</p>
      {touched && problems.length > 0 && <Note tone="crit">{problems.map((p) => m.problems[p]).join(t.ui.join.clause)}</Note>}
      {ruleText && <Note tone="crit">{fill(ruleText, (rule?.params ?? {}) as Record<string, string | number>)}</Note>}
    </Modal>
  );
}
