"use client";

/** 加成员：一次贴几个邮箱，都给同一级。逐个写结果；没加上的留在框里能改，改好再加。等级、上限由后端给 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { reauthNeeded } from "@/lib/login/account-failure";
import { memberWriteFailure, pastedEmails } from "@/lib/members/member-input";
import { addMembersMutation, type AddedMember } from "@/queries/admin";
import { accountRulesQuery, authProvidersQuery } from "@/queries/session";
import type { Reauth } from "@/ui/account/useReauth";
import { fill } from "@/lib/format/template";
import { Field, Note } from "@/ui/primitives/layout";
import { Modal } from "@/ui/overlays/Modal";
import { Btn } from "@/ui/primitives/basic";

export interface AddMembersDraft {
  text: string;
  role: number;
}

interface Props {
  initial: AddMembersDraft;
  roles: number[];
  max: number;
  guard: (action: () => Promise<unknown>, draft: AddMembersDraft) => ReturnType<Reauth["guard"]>;
  onClose: () => void;
}

export function AddMembersModal({ initial, roles, max, guard, onClose }: Props) {
  const { t } = useI18n();
  const m = t.ui.members;
  const a = m.add;
  const names = t.ui.levels.names as Record<number, string>;
  const [draft, setDraft] = useState(initial);
  const [results, setResults] = useState<AddedMember[]>([]);
  const add = useMutation(addMembersMutation());
  const emails = pastedEmails(draft.text);
  const leftOver = results.some((r) => r.result === "invalid");

  const submit = () =>
    void guard(async () => {
      const answer = await add.mutateAsync({ emails, role: draft.role });
      const added = answer.filter((r) => r.result === "added").length;
      if (added === answer.length) {
        toast(fill(a.done, { n: added }));
        onClose();
        return;
      }
      setResults(answer);
      setDraft({ ...draft, text: answer.filter((r) => r.result === "invalid").map((r) => r.email).join("\n") });
    }, draft).catch(() => {}); // 没加成的原因写在下面

  return (
    <Modal
      title={a.title}
      onClose={onClose}
      footer={
        <>
          <Btn onClick={onClose}>{results.length > 0 ? t.ui.common.close : t.ui.common.cancel}</Btn>
          <Btn variant="primary" onClick={submit} disabled={add.isPending || emails.length === 0 || emails.length > max}>
            {add.isPending ? t.ui.common.working : emails.length > 0 ? fill(a.confirm, { n: emails.length }) : a.confirmNone}
          </Btn>
        </>
      }
    >
      {results.length > 0 && (
        <ul className="added" role="status">
          {results.map((r) => (
            <li key={r.email}>
              <span className="mono">{r.email}</span>
              <span className={r.result === "invalid" ? "t-warn" : "mut2"}>{a.results[r.result]}</span>
            </li>
          ))}
        </ul>
      )}
      <Field label={a.emails} hint={emails.length > max ? <span className="field-error">{fill(a.tooMany, { max, n: emails.length })}</span> : leftOver ? a.emailsAgain : undefined}>
        <textarea className="input mono" rows={4} autoComplete="off" spellCheck={false} placeholder="name@example.com" value={draft.text} onChange={(e) => setDraft({ ...draft, text: e.target.value })} />
      </Field>
      <Field label={m.level} hint={m.levelHint}>
        <select className="input" value={draft.role} onChange={(e) => setDraft({ ...draft, role: Number(e.target.value) })}>
          {roles.map((l) => <option key={l} value={l}>{`${l} · ${names[l]}`}</option>)}
        </select>
      </Field>
      <p className="sm mut"><HowTheyGetIn /></p>
      <p className="sm mut">{t.ui.common.auditNote}</p>
      {add.isError && !reauthNeeded(add.error) && <Note tone="crit" icon="alert">{m.failures[memberWriteFailure(add.error)]}</Note>}
    </Modal>
  );
}

/** 加好之后他们怎么进来：看开着哪几家外部登录、能不能寄验证码；没取到时先不说 */
function HowTheyGetIn() {
  const { t } = useI18n();
  const a = t.ui.members.add;
  const providers = useQuery(authProvidersQuery()).data;
  const rules = useQuery(accountRulesQuery()).data;
  if (!providers || !rules) return a.notTold;
  const external = providers.map((p) => p.displayName).join(t.ui.join.list);
  const how = external ? (rules.canMailCode ? a.byBoth : a.byExternal) : rules.canMailCode ? a.byCode : a.byLink;
  return fill(how, { providers: external }) + t.ui.join.sentence + a.notTold;
}
