"use client";

/**
 * 用户的几个弹窗：新建、改等级、给设定码（含重置密码）、只显示一次的设定码、退出他的登录、删除。
 * 建号、给设定码、改成管理员、重新启用管理员要先确认是本人：接口说要才弹小窗（guard，由页面给），确认完接着做，填过的不动；
 * 要离开这一页去确认的（用外部账号登录的管理员），离开前把弹窗里的内容留在这个标签页，回来再打开。
 */
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import type { UserListItem, UserRoleValue } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { deleteUserMutation, issueSetupCodeMutation, registerUserMutation, updateUserRoleMutation, type SetupCode } from "@/queries/admin";
import { newUserBody, userRuleProblem, userWriteFailure, type NewUserDraft } from "@/lib/user-input";
import { fill } from "@/ui/format/template";
import type { Reauth } from "@/ui/account/useReauth";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { EndLoginsModal } from "./EndLoginsModal";
import { NewUserModal } from "./NewUserModal";
import { SetupCodeModal } from "./SetupCodeModal";
import { SetupCodeRequestModal } from "./SetupCodeRequestModal";

/** 前四种能留下来、回来接着做；设定码⛔ 不留。enable 只在回来接着做时用：平时拨开关就启用，不弹窗 */
export type UserDialog =
  | { kind: "newUser"; draft: NewUserDraft }
  | { kind: "role"; user: UserListItem; role: UserRoleValue }
  | { kind: "requestCode"; user: UserListItem; stolen: boolean }
  | { kind: "enable"; user: UserListItem }
  | { kind: "setupCode"; title: string; name: string; userId?: number; code: SetupCode }
  | { kind: "endLogins"; user: UserListItem }
  | { kind: "deleteUser"; user: UserListItem };

const RESUMABLE = ["newUser", "role", "requestCode", "enable"];

/** 离开去确认身份之前留下的弹窗；不是这里认得的样子时为 null */
export function resumedDialog(doing: unknown): UserDialog | null {
  const kind = (doing as { kind?: unknown } | null)?.kind;
  return typeof kind === "string" && RESUMABLE.includes(kind) ? (doing as UserDialog) : null;
}

interface Props {
  dialog: UserDialog | null;
  setDialog: (d: UserDialog | null) => void;
  levels: number[];
  guard: Reauth["guard"];
  enable: { pending: boolean; run: (user: UserListItem) => void };
}

export function UserDialogs({ dialog, setDialog, levels, guard, enable }: Props) {
  const { t } = useI18n();
  const m = t.ui.members;
  const names = t.ui.levels.names as Record<number, string>;
  const register = useMutation(registerUserMutation());
  const setRole = useMutation(updateUserRoleMutation());
  const issue = useMutation(issueSetupCodeMutation());
  const remove = useMutation(deleteUserMutation());
  const close = () => {
    register.reset();
    setDialog(null);
  };
  const fail = (e: unknown) => {
    if (!userRuleProblem(e)) toast(`${t.ui.common.failedPrefix}${m.failures[userWriteFailure(e)]}`); // 某一格不合格的显示在表单里
  };
  /** 做一件可能要先确认是本人的事；doing 是要留下来接着做的弹窗 */
  const guarded = (doing: UserDialog, action: () => Promise<unknown>) => void guard(action, doing).catch(fail);

  const create = (draft: NewUserDraft) =>
    guarded({ kind: "newUser", draft }, () =>
      register.mutateAsync({
        user: newUserBody(draft),
        deliver: (code) => {
          if (code) return setDialog({ kind: "setupCode", title: m.setupCode.created, name: draft.displayName.trim() || code.username, code });
          toast(m.setupCode.failed);
          setDialog(null);
        },
      }),
    );
  const changeRole = (user: UserListItem, role: UserRoleValue) =>
    guarded({ kind: "role", user, role }, async () => {
      await setRole.mutateAsync({ userId: user.id, role });
      toast(m.userSaved);
      setDialog(null);
    });
  const issueCode = (user: UserListItem, stolen: boolean) =>
    guarded({ kind: "requestCode", user, stolen }, () =>
      issue.mutateAsync({ userId: user.id, revokeNow: stolen, deliver: (code) => setDialog({ kind: "setupCode", title: m.setupCode.issued, name: user.name, userId: user.id, code }) }),
    );

  return (
    <>
      {dialog?.kind === "newUser" && <NewUserModal initial={dialog.draft} levels={levels} pending={register.isPending} error={register.error} onCreate={create} onClose={close} />}
      {dialog?.kind === "requestCode" && <SetupCodeRequestModal user={dialog.user} stolen={dialog.stolen} pending={issue.isPending} onIssue={(stolen) => issueCode(dialog.user, stolen)} onClose={close} />}
      {dialog?.kind === "setupCode" && <SetupCodeModal title={dialog.title} name={dialog.name} userId={dialog.userId} code={dialog.code} onClose={close} />}
      {dialog?.kind === "endLogins" && <EndLoginsModal user={dialog.user} onClose={close} />}
      {dialog?.kind === "role" && (
        <ConfirmModal title={m.roleChangeTitle} confirm={t.ui.common.save} pending={setRole.isPending} onClose={close} onConfirm={() => changeRole(dialog.user, dialog.role)}>
          <p className="sm mut">
            {fill(m.roleChangeBody, { name: dialog.user.name, from: `${dialog.user.role} · ${names[dialog.user.role]}`, to: `${dialog.role} · ${names[dialog.role]}` })}
          </p>
          <p className="sm mut">{t.ui.common.auditNote}</p>
        </ConfirmModal>
      )}
      {dialog?.kind === "enable" && (
        <ConfirmModal title={fill(m.enableTitle, { name: dialog.user.name })} confirm={m.enable} pending={enable.pending} onClose={close} onConfirm={() => enable.run(dialog.user)}>
          <p className="sm mut">{m.enableBody}</p>
          <p className="sm mut">{t.ui.common.auditNote}</p>
        </ConfirmModal>
      )}
      {dialog?.kind === "deleteUser" && (
        <ConfirmModal
          danger
          title={m.deleteUserTitle}
          confirm={t.ui.common.delete}
          pending={remove.isPending}
          onClose={close}
          onConfirm={() =>
            remove.mutate(dialog.user.id, {
              onSuccess: () => {
                toast(m.userDeleted);
                close();
              },
              onError: fail,
            })
          }
        >
          <p className="sm mut">{fill(m.deleteUserBody, { name: dialog.user.name })}</p>
        </ConfirmModal>
      )}
    </>
  );
}
