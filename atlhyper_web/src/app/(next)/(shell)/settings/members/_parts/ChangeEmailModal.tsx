"use client";

/**
 * 改一个人在名单上的邮箱，与让他重新注册（邮箱不变）：两件事后果一样 —— 登录方式全部作废，记录和等级留着。
 * 没做成、没做干净时留在这里，再点一次
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useI18n } from "@/i18n/context";
import { reauthNeeded } from "@/lib/login/account-failure";
import { emailProblem, memberWriteFailure, sameEmail } from "@/lib/members/member-input";
import { memberLabel } from "@/lib/members/member-label";
import { changeMemberEmailMutation } from "@/queries/admin";
import { accountRulesQuery } from "@/queries/session";
import type { MemberListItem } from "@/types/auth";
import { useProviderName } from "@/ui/account/useProviderName";
import type { Reauth } from "@/ui/account/useReauth";
import { fill } from "@/lib/format/template";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { Modal, ModalActions } from "@/ui/overlays/Modal";
import { Field, Note } from "@/ui/primitives/layout";

interface Props<Draft> {
  member: MemberListItem;
  guard: (action: () => Promise<unknown>, draft: Draft) => ReturnType<Reauth["guard"]>;
  onClose: () => void;
}

export function ChangeEmailModal({ member, initial, guard, onClose }: Props<string> & { initial: string }) {
  const { t } = useI18n();
  const m = t.ui.members;
  const c = m.changeEmail;
  const providerName = useProviderName(member.kind === "social");
  const [email, setEmail] = useState(initial);
  const change = useMutation(changeMemberEmailMutation());
  const problem = change.isError ? emailProblem(change.error) : null;
  const same = sameEmail(email, member.email);
  const submit = () => {
    if (email.trim() === "" || same || change.isPending) return;
    void guard(async () => {
      await change.mutateAsync({ userId: member.id, email: email.trim() });
      toast(c.done);
      onClose();
    }, email).catch(() => {}); // 没改成的原因写在下面
  };
  const consequence = !member.registeredAt ? c.notRegistered : member.kind === "social" ? fill(c.external, { provider: providerName(member.upstream) }) : c.password;
  return (
    <Modal title={fill(c.title, { name: memberLabel(member).name })} onClose={onClose} footer={<ModalActions onCancel={onClose} onConfirm={submit} confirm={c.confirm} pending={change.isPending} disabled={email.trim() === "" || same} />}>
      <form
        noValidate // 是不是邮箱由后端说
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <Field label={c.field} hint={same ? c.same : problem ? <span className="field-error">{c[problem]}</span> : undefined}>
          <input
            className="input"
            type="email"
            autoComplete="off"
            value={email}
            onChange={(e) => {
              setEmail(e.target.value);
              if (problem) change.reset();
            }}
          />
        </Field>
      </form>
      {member.registeredAt ? <Note tone="warn" icon="alert">{consequence}</Note> : <p className="sm mut">{consequence}</p>}
      <NoticeByMail member={member} text={c.notice} />
      <p className="sm mut">{t.ui.common.auditNote}</p>
      {problem === null && <Failure error={change.error} />}
    </Modal>
  );
}

export function ReregisterModal({ member, guard, onClose }: Props<undefined>) {
  const { t } = useI18n();
  const r = t.ui.members.reregister;
  const change = useMutation(changeMemberEmailMutation());
  const submit = () =>
    void guard(async () => {
      await change.mutateAsync({ userId: member.id, email: member.email });
      toast(r.done);
      onClose();
    }, undefined).catch(() => {});
  return (
    <ConfirmModal title={fill(r.title, { name: memberLabel(member).name })} confirm={r.confirm} pending={change.isPending} onClose={onClose} onConfirm={submit}>
      <Note tone="warn" icon="alert">{fill(member.kind === "social" ? r.external : r.password, { email: member.email })}</Note>
      <NoticeByMail member={member} text={r.notice} />
      <p className="sm mut">{t.ui.common.auditNote}</p>
      <Failure error={change.error} />
    </ConfirmModal>
  );
}

/** 现在的邮箱会收到通知：配了发信、他有邮箱、注册过的才寄 */
function NoticeByMail({ member, text }: { member: MemberListItem; text: string }) {
  const rules = useQuery(accountRulesQuery()).data;
  return rules?.canMailCode && member.email !== "" && member.registeredAt ? <p className="sm mut">{text}</p> : null;
}

/** 要先确认是本人的不算没成：另有小窗 */
function Failure({ error }: { error: unknown }) {
  const { t } = useI18n();
  return error && !reauthNeeded(error) ? <Note tone="crit" icon="alert">{t.ui.members.failures[memberWriteFailure(error)]}</Note> : null;
}
