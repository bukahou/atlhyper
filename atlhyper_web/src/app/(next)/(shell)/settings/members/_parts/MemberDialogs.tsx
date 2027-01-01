"use client";

/**
 * 成员名单的几个弹窗：加成员、改等级、改邮箱、让他重新注册、给注册链接、退出他的登录、删除。
 * 加管理员、改成管理员、重新启用管理员、改邮箱、给链接要先确认是本人：接口说要才弹小窗（guard，由页面给），确认完接着做，填过的不动；
 * 要离开这一页去确认的（用外部账号登录的管理员），离开前把弹窗里的内容留在这个标签页，回来再打开。
 */
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { MemberListItem, UserRoleValue } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { memberWriteFailure } from "@/lib/members/member-input";
import { memberLabel } from "@/lib/members/member-label";
import { deleteUserMutation, issueSetupCodeMutation, updateUserRoleMutation, type SetupCode } from "@/queries/admin";
import { accountRulesQuery } from "@/queries/session";
import { fill } from "@/lib/format/template";
import type { Reauth } from "@/ui/account/useReauth";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { AddMembersModal, type AddMembersDraft } from "./AddMembersModal";
import { ChangeEmailModal, ReregisterModal } from "./ChangeEmailModal";
import { EndLoginsModal } from "./EndLoginsModal";
import { RegisterLinkModal } from "./RegisterLinkModal";

/** RESUMABLE 的能留下来、回来接着做；链接⛔ 不留。enable 只在回来接着做时用：平时拨开关就启用，不弹窗 */
export type MemberDialog =
  | { kind: "add"; draft: AddMembersDraft }
  | { kind: "role"; member: MemberListItem; role: UserRoleValue }
  | { kind: "changeEmail"; member: MemberListItem; email: string }
  | { kind: "reregister"; member: MemberListItem }
  | { kind: "askLink"; member: MemberListItem }
  | { kind: "enable"; member: MemberListItem }
  | { kind: "link"; name: string; code: SetupCode }
  | { kind: "endLogins"; member: MemberListItem }
  | { kind: "delete"; member: MemberListItem };

const RESUMABLE = ["add", "role", "changeEmail", "reregister", "askLink", "enable"];

/** 离开去确认身份之前留下的弹窗；不是这里认得的样子时为 null */
export function resumedDialog(doing: unknown): MemberDialog | null {
  const kind = (doing as { kind?: unknown } | null)?.kind;
  return typeof kind === "string" && RESUMABLE.includes(kind) ? (doing as MemberDialog) : null;
}

interface Props {
  dialog: MemberDialog | null;
  setDialog: (d: MemberDialog | null) => void;
  /** 加成员时可给的等级、一次最多几个 */
  adding: { roles: number[]; max: number };
  guard: Reauth["guard"];
  enable: { pending: boolean; run: (member: MemberListItem) => void };
}

export function MemberDialogs({ dialog, setDialog, adding, guard, enable }: Props) {
  const { t } = useI18n();
  const m = t.ui.members;
  const names = t.ui.levels.names as Record<number, string>;
  const setRole = useMutation(updateUserRoleMutation());
  const issue = useMutation(issueSetupCodeMutation());
  const canMailCode = useQuery(accountRulesQuery()).data?.canMailCode ?? false;
  const remove = useMutation(deleteUserMutation());
  const close = () => setDialog(null);
  const fail = (e: unknown) => toast(`${t.ui.common.failedPrefix}${m.failures[memberWriteFailure(e)]}`);
  const auditNote = <p className="sm mut">{t.ui.common.auditNote}</p>;

  if (dialog === null) return null;
  switch (dialog.kind) {
    case "add":
      return <AddMembersModal initial={dialog.draft} {...adding} guard={(action, draft) => guard(action, { kind: "add", draft } satisfies MemberDialog)} onClose={close} />;
    case "changeEmail":
      return <ChangeEmailModal member={dialog.member} initial={dialog.email} guard={(action, email) => guard(action, { ...dialog, email } satisfies MemberDialog)} onClose={close} />;
    case "reregister":
      return <ReregisterModal member={dialog.member} guard={(action) => guard(action, dialog)} onClose={close} />;
    case "endLogins":
      return <EndLoginsModal member={dialog.member} onClose={close} />;
    case "link":
      return <RegisterLinkModal name={dialog.name} code={dialog.code} onClose={close} />;
    case "role": {
      const { member, role } = dialog;
      const change = async () => {
        await setRole.mutateAsync({ userId: member.id, role });
        toast(m.saved);
        close();
      };
      return (
        <ConfirmModal title={m.roleChangeTitle} confirm={t.ui.common.save} pending={setRole.isPending} onClose={close} onConfirm={() => void guard(change, dialog).catch(fail)}>
          <p className="sm mut">{fill(m.roleChangeBody, { name: memberLabel(member).name, from: `${member.role} · ${names[member.role]}`, to: `${role} · ${names[role]}` })}</p>
          {auditNote}
        </ConfirmModal>
      );
    }
    case "askLink": {
      const name = memberLabel(dialog.member).name;
      const give = () => issue.mutateAsync({ userId: dialog.member.id, deliver: (code) => setDialog({ kind: "link", name, code }) });
      return (
        <ConfirmModal title={fill(m.link.askTitle, { name })} confirm={m.link.issue} pending={issue.isPending} onClose={close} onConfirm={() => void guard(give, dialog).catch(fail)}>
          {canMailCode && <p className="sm">{m.link.askWhen}</p>}
          <p className="sm mut">{m.link.askBody}</p>
          {auditNote}
        </ConfirmModal>
      );
    }
    case "enable":
      return (
        <ConfirmModal title={fill(m.enableTitle, { name: memberLabel(dialog.member).name })} confirm={m.enable} pending={enable.pending} onClose={close} onConfirm={() => enable.run(dialog.member)}>
          <p className="sm mut">{m.enableBody}</p>
          {auditNote}
        </ConfirmModal>
      );
    case "delete": {
      const done = () => {
        toast(m.deleted);
        close();
      };
      return (
        <ConfirmModal danger title={fill(m.deleteTitle, { name: memberLabel(dialog.member).name })} confirm={m.deleteConfirm} pending={remove.isPending} onClose={close} onConfirm={() => remove.mutate(dialog.member.id, { onSuccess: done, onError: fail })}>
          <p className="sm mut">{m.deleteBody}</p>
          {auditNote}
        </ConfirmModal>
      );
    }
  }
}
