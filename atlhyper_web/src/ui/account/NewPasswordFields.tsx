"use client";

/** 新密码的两格（规则照后端说）；两遍不一样时在第二格下面说 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { accountRulesQuery } from "@/queries/session";
import { fill } from "@/lib/format/template";
import { Field } from "@/ui/primitives/layout";

export interface NewPasswordDraft {
  next: string;
  again: string;
}

export const samePassword = (d: NewPasswordDraft) => d.next !== "" && d.next === d.again;

export function NewPasswordFields({ draft, onChange }: { draft: NewPasswordDraft; onChange: (d: NewPasswordDraft) => void }) {
  const { t } = useI18n();
  const a = t.ui.account;
  const rules = useQuery(accountRulesQuery()).data;
  const mismatch = draft.again !== "" && draft.next !== draft.again;
  return (
    <>
      <Field label={a.next} hint={rules ? fill(a.rule, { min: rules.minPasswordLength }) : undefined}>
        <input className="input" type="password" autoComplete="new-password" value={draft.next} onChange={(e) => onChange({ ...draft, next: e.target.value })} />
      </Field>
      <Field label={a.again} hint={mismatch ? <span className="field-error">{a.mismatch}</span> : undefined}>
        <input className="input" type="password" autoComplete="new-password" value={draft.again} onChange={(e) => onChange({ ...draft, again: e.target.value })} />
      </Field>
    </>
  );
}
