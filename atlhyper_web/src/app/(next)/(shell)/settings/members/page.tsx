"use client";

/**
 * 设置 · 成员与权限：成员名单、服务账号、四个等级。需要 user.manage；没有时整页演示数据 + 横幅。
 * 等级的取值来自后端（权限表的 levels、名单与服务账号各自的 assignableRoles），这里不写死。
 */
import { useEffect, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ServiceAccountView } from "@/api/service-accounts";
import type { MemberListItem } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { permissionTableQuery, unlockUserMutation, updateUserStatusMutation, userListQuery } from "@/queries/admin";
import { deleteServiceAccountMutation, revokeAPITokenMutation, serviceAccountsQuery, updateServiceAccountMutation } from "@/queries/service-accounts";
import { serviceAccountFailure } from "@/lib/members/service-account-input";
import { memberWriteFailure } from "@/lib/members/member-input";
import { resumeStore } from "@/lib/login/reauth-resume";
import { useAuthStore } from "@/store/authStore";
import { MOCK_MEMBERS } from "@/mock/users";
import { MOCK_SERVICE_ACCOUNTS, MOCK_SERVICE_ACCOUNT_LIMITS } from "@/mock/service-accounts";
import { useReauth } from "@/ui/account/useReauth";
import { fill } from "@/lib/format/template";
import { Btn } from "@/ui/primitives/basic";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import { SettingsFrame, useSettingsMode } from "@/ui/settings/SettingsFrame";
import { paths } from "@/lib/paths";
import { AccountsCard } from "./_parts/AccountsCard";
import { LevelsCard } from "./_parts/LevelsCard";
import { MemberDialogs, resumedDialog, type MemberDialog } from "./_parts/MemberDialogs";
import { MembersCard } from "./_parts/MembersCard";
import type { MenuAction } from "./_parts/MemberMenu";
import { AccountModal } from "./_parts/AccountModal";
import { IssueTokenModal, type TokenDraft } from "./_parts/IssueTokenModal";

type Dialog =
  | { kind: "account"; editing: ServiceAccountView | null }
  | { kind: "issue"; accountId: number; draft?: TokenDraft }
  | { kind: "deleteAccount"; account: ServiceAccountView }
  | { kind: "revoke"; account: ServiceAccountView; tokenId: number };

/** 离开去确认身份之前正在签令牌：回来接着签 */
function resumedToken(doing: unknown): Extract<Dialog, { kind: "issue" }> | null {
  return (doing as { kind?: unknown } | null)?.kind === "issue" ? (doing as Extract<Dialog, { kind: "issue" }>) : null;
}

/** 「⋯」里点了就开弹窗的；解开锁定不用再问 */
function dialogFor(action: Exclude<MenuAction, "unlock">, member: MemberListItem): MemberDialog {
  switch (action) {
    case "setup_code":
      return { kind: "askLink", member };
    case "change_email":
      return { kind: "changeEmail", member, email: "" };
    case "reregister":
      return { kind: "reregister", member };
    case "end_logins":
      return { kind: "endLogins", member };
    case "delete":
      return { kind: "delete", member };
  }
}

export default function MembersPage() {
  const { t } = useI18n();
  const m = t.ui.members;
  const s = t.serviceAccounts;
  const mode = useSettingsMode("members");
  const real = mode === "real";
  const roster = useQuery(userListQuery(real));
  const accounts = useQuery(serviceAccountsQuery(real));
  const table = useQuery(permissionTableQuery());
  const levels = table.data?.levels ?? [];
  // 去外部登录那边确认过身份回来：把离开前开着的弹窗连同填过的内容打开
  const [resumedInto] = useState(() => {
    const doing = resumeStore.take(useAuthStore.getState().user?.id ?? 0, paths.settings("members"));
    return { token: resumedToken(doing), member: resumedDialog(doing) };
  });
  const [dialog, setDialog] = useState<Dialog | null>(resumedInto.token);
  const close = () => setDialog(null);
  const [memberDialog, setMemberDialog] = useState<MemberDialog | null>(resumedInto.member);
  const resumed = resumedInto.token !== null || resumedInto.member !== null;
  const resumedText = t.ui.account.reauth.resumed;
  useEffect(() => {
    if (resumed) toast(resumedText, { id: "reauth-resumed" });
  }, [resumed, resumedText]);

  const reauth = useReauth(paths.settings("members"));
  const setStatus = useMutation(updateUserStatusMutation());
  const unlock = useMutation(unlockUserMutation());
  const updateAccount = useMutation(updateServiceAccountMutation());
  const delAccount = useMutation(deleteServiceAccountMutation());
  const revoke = useMutation(revokeAPITokenMutation());

  const memberFail = (e: unknown) => toast(`${t.ui.common.failedPrefix}${m.failures[memberWriteFailure(e)]}`);
  const accountFail = (op: "update" | "delete" | "revoke") => (e: unknown) => toast(`${t.ui.common.failedPrefix}${s.errors[serviceAccountFailure(e, op)]}`);
  const done = (text: string) => () => {
    toast(text);
    close();
  };

  /** 停用、启用。重新启用一个管理员时接口会要求先确认是本人 */
  const setEnabled = (member: MemberListItem, enabled: boolean) =>
    void reauth
      .guard(() => setStatus.mutateAsync({ userId: member.id, status: enabled ? 1 : 0 }), { kind: "enable", member } satisfies MemberDialog)
      .then((did) => {
        if (!did) return;
        toast(m.saved);
        setMemberDialog(null);
      })
      .catch(memberFail);

  const addMembers = real ? (
    <Btn variant="primary" small icon="plus" disabled={!roster.data} onClick={() => setMemberDialog({ kind: "add", draft: { text: "", role: roster.data?.defaultRole ?? 0 } })}>{m.addMembers}</Btn>
  ) : (
    <LockedAction need="user.manage">{m.addMembers}</LockedAction>
  );

  const accountsView = (list: ServiceAccountView[], limits: typeof MOCK_SERVICE_ACCOUNT_LIMITS) => (
    <AccountsCard
      accounts={list}
      maxLevel={Math.max(...limits.assignableRoles)}
      maxActiveTokens={limits.maxActiveTokens}
      real={real}
      onAdd={() => setDialog({ kind: "account", editing: null })}
      onIssue={(a) => setDialog({ kind: "issue", accountId: a.id })}
      onEdit={(a) => setDialog({ kind: "account", editing: a })}
      onEnabled={(a, enabled) =>
        updateAccount.mutate({ accountId: a.id, request: { displayName: a.displayName, role: a.role, enabled } }, { onSuccess: () => toast(s.updatedToast), onError: accountFail("update") })
      }
      onDelete={(a) => setDialog({ kind: "deleteAccount", account: a })}
      onRevoke={(a, tokenId) => setDialog({ kind: "revoke", account: a, tokenId })}
    />
  );
  const membersView = (members: MemberListItem[], onlyExternalAdmins: boolean) => (
    <MembersCard
      members={members}
      onlyExternalAdmins={onlyExternalAdmins}
      levels={levels}
      real={real}
      onRole={(member, role) => setMemberDialog({ kind: "role", member, role })}
      onEnabled={setEnabled}
      onAction={(member, action) =>
        action === "unlock" ? unlock.mutate(member.id, { onSuccess: () => toast(m.unlocked), onError: memberFail }) : setMemberDialog(dialogFor(action, member))
      }
    />
  );

  return (
    <SettingsFrame section="members" mode={mode} actions={addMembers}>
      {real ? <QueryBlock query={roster}>{(d) => membersView(d.members, d.onlyExternalAdmins)}</QueryBlock> : membersView(MOCK_MEMBERS, false)}
      {real ? <QueryBlock query={accounts}>{(d) => accountsView(d.accounts, d.limits)}</QueryBlock> : accountsView(MOCK_SERVICE_ACCOUNTS, MOCK_SERVICE_ACCOUNT_LIMITS)}
      <LevelsCard />

      {real && roster.data && (
        <MemberDialogs
          dialog={memberDialog}
          setDialog={setMemberDialog}
          adding={{ roles: roster.data.assignableRoles, max: roster.data.maxPerAdd }}
          guard={reauth.guard}
          enable={{ pending: setStatus.isPending, run: (member) => setEnabled(member, true) }}
        />
      )}
      {dialog?.kind === "account" && accounts.data && <AccountModal editing={dialog.editing} levels={accounts.data.limits.assignableRoles} onClose={close} />}
      {dialog?.kind === "issue" && (() => {
        const account = accounts.data?.accounts.find((a) => a.id === dialog.accountId);
        return account && accounts.data && (
          <IssueTokenModal
            account={account}
            draft={dialog.draft}
            maxExpiresInDays={accounts.data.limits.maxExpiresInDays}
            defaultExpiresInDays={accounts.data.limits.defaultExpiresInDays}
            guard={(action, draft) => reauth.guard(action, { kind: "issue", accountId: account.id, draft } satisfies Dialog)}
            onClose={close}
          />
        );
      })()}
      {dialog?.kind === "deleteAccount" && (
        <ConfirmModal danger title={s.deleteConfirmTitle} confirm={t.ui.common.delete} pending={delAccount.isPending} onClose={close} onConfirm={() => delAccount.mutate(dialog.account.id, { onSuccess: done(s.deletedToast), onError: accountFail("delete") })}>
          <p className="sm mut">{fill(s.deleteConfirmMessage, { name: dialog.account.name })}</p>
        </ConfirmModal>
      )}
      {dialog?.kind === "revoke" && (() => {
        const token = dialog.account.tokens.find((tk) => tk.id === dialog.tokenId);
        return (
          <ConfirmModal danger title={s.revokeConfirmTitle} confirm={s.revokeToken} pending={revoke.isPending} onClose={close} onConfirm={() => revoke.mutate({ accountId: dialog.account.id, tokenId: dialog.tokenId }, { onSuccess: done(s.revokedToast), onError: accountFail("revoke") })}>
            <p className="sm mut">{fill(s.revokeConfirmMessage, { name: token?.name ?? "", prefix: token?.tokenPrefix ?? "" })}</p>
          </ConfirmModal>
        );
      })()}
      {reauth.dialog /* 放最后：要盖得住上面的弹窗 */}
    </SettingsFrame>
  );
}
