"use client";

/**
 * 设置 · 成员与权限：用户、服务账号、四个等级。需要 user.manage；没有时整页演示数据 + 横幅。
 * 等级的取值来自后端（权限表的 levels、服务账号的 assignableRoles），这里不写死。
 */
import { useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import type { ServiceAccountView } from "@/api/service-accounts";
import type { UserListItem, UserRoleValue } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { deleteUserMutation, permissionTableQuery, updateUserRoleMutation, updateUserStatusMutation, userListQuery } from "@/queries/admin";
import { deleteServiceAccountMutation, revokeAPITokenMutation, serviceAccountsQuery, updateServiceAccountMutation } from "@/queries/service-accounts";
import { serviceAccountFailure } from "@/lib/service-account-input";
import { userWriteFailure } from "@/lib/user-input";
import { MOCK_USERS } from "@/mock/users";
import { MOCK_SERVICE_ACCOUNTS, MOCK_SERVICE_ACCOUNT_LIMITS } from "@/mock/service-accounts";
import { fill } from "@/ui/format/template";
import { Btn } from "@/ui/primitives/basic";
import { ConfirmModal } from "@/ui/overlays/ConfirmModal";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { LockedAction } from "@/ui/states/Locked";
import { SettingsFrame, useSettingsMode } from "@/ui/settings/SettingsFrame";
import { UsersCard } from "./_parts/UsersCard";
import { AccountsCard } from "./_parts/AccountsCard";
import { LevelsCard } from "./_parts/LevelsCard";
import { NewUserModal } from "./_parts/NewUserModal";
import { AccountModal } from "./_parts/AccountModal";
import { IssueTokenModal } from "./_parts/IssueTokenModal";

type Dialog =
  | { kind: "newUser" }
  | { kind: "role"; user: UserListItem; role: UserRoleValue }
  | { kind: "deleteUser"; user: UserListItem }
  | { kind: "account"; editing: ServiceAccountView | null }
  | { kind: "issue"; account: ServiceAccountView }
  | { kind: "deleteAccount"; account: ServiceAccountView }
  | { kind: "revoke"; account: ServiceAccountView; tokenId: number };

export default function MembersPage() {
  const { t } = useI18n();
  const m = t.ui.members;
  const s = t.serviceAccounts;
  const names = t.ui.levels.names as Record<number, string>;
  const mode = useSettingsMode("user.manage");
  const real = mode === "real";
  const users = useQuery(userListQuery(real));
  const accounts = useQuery(serviceAccountsQuery(real));
  const table = useQuery(permissionTableQuery());
  const levels = table.data?.levels ?? [];
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const close = () => setDialog(null);

  const setRole = useMutation(updateUserRoleMutation());
  const setStatus = useMutation(updateUserStatusMutation());
  const delUser = useMutation(deleteUserMutation());
  const updateAccount = useMutation(updateServiceAccountMutation());
  const delAccount = useMutation(deleteServiceAccountMutation());
  const revoke = useMutation(revokeAPITokenMutation());

  const userFail = (e: unknown) => {
    const f = userWriteFailure(e);
    toast(`${t.ui.common.failedPrefix}${f === "conflict" ? m.failures.conflictAdmin : m.failures[f]}`);
  };
  const accountFail = (op: "update" | "delete" | "revoke") => (e: unknown) => toast(`${t.ui.common.failedPrefix}${s.errors[serviceAccountFailure(e, op)]}`);
  const done = (text: string) => () => {
    toast(text);
    close();
  };

  const actions = real ? (
    <>
      <Btn small icon="plus" onClick={() => setDialog({ kind: "newUser" })} disabled={levels.length === 0}>{m.newUser}</Btn>
      <Btn small variant="primary" icon="plus" onClick={() => setDialog({ kind: "account", editing: null })} disabled={!accounts.data}>{m.newServiceAccount}</Btn>
    </>
  ) : (
    <>
      <LockedAction need="user.manage">{m.newUser}</LockedAction>
      <LockedAction need="user.manage">{m.newServiceAccount}</LockedAction>
    </>
  );

  const accountsView = (list: ServiceAccountView[], limits: typeof MOCK_SERVICE_ACCOUNT_LIMITS) => (
    <AccountsCard
      accounts={list}
      maxLevel={Math.max(...limits.assignableRoles)}
      maxActiveTokens={limits.maxActiveTokens}
      real={real}
      onIssue={(a) => setDialog({ kind: "issue", account: a })}
      onEdit={(a) => setDialog({ kind: "account", editing: a })}
      onEnabled={(a, enabled) =>
        updateAccount.mutate({ accountId: a.id, request: { displayName: a.displayName, role: a.role, enabled } }, { onSuccess: () => toast(s.updatedToast), onError: accountFail("update") })
      }
      onDelete={(a) => setDialog({ kind: "deleteAccount", account: a })}
      onRevoke={(a, tokenId) => setDialog({ kind: "revoke", account: a, tokenId })}
    />
  );
  const usersView = (list: UserListItem[]) => (
    <UsersCard
      users={list}
      levels={levels}
      real={real}
      onRole={(u, role) => setDialog({ kind: "role", user: u, role })}
      onEnabled={(u, enabled) => setStatus.mutate({ userId: u.id, status: enabled ? 1 : 0 }, { onSuccess: () => toast(m.userSaved), onError: userFail })}
      onDelete={(u) => setDialog({ kind: "deleteUser", user: u })}
    />
  );

  return (
    <SettingsFrame section="members" mode={mode} actions={actions}>
      {real ? <QueryBlock query={users}>{usersView}</QueryBlock> : usersView(MOCK_USERS)}
      {real ? <QueryBlock query={accounts}>{(d) => accountsView(d.accounts, d.limits)}</QueryBlock> : accountsView(MOCK_SERVICE_ACCOUNTS, MOCK_SERVICE_ACCOUNT_LIMITS)}
      <LevelsCard />

      {dialog?.kind === "newUser" && <NewUserModal levels={levels} onClose={close} />}
      {dialog?.kind === "account" && accounts.data && <AccountModal editing={dialog.editing} levels={accounts.data.limits.assignableRoles} onClose={close} />}
      {dialog?.kind === "issue" && accounts.data && (
        <IssueTokenModal account={dialog.account} maxExpiresInDays={accounts.data.limits.maxExpiresInDays} defaultExpiresInDays={accounts.data.limits.defaultExpiresInDays} onClose={close} />
      )}
      {dialog?.kind === "role" && (
        <ConfirmModal title={m.roleChangeTitle} confirm={t.ui.common.save} pending={setRole.isPending} onClose={close} onConfirm={() => setRole.mutate({ userId: dialog.user.id, role: dialog.role }, { onSuccess: done(m.userSaved), onError: userFail })}>
          <p className="sm mut">
            {fill(m.roleChangeBody, { name: dialog.user.displayName || dialog.user.username, from: `${dialog.user.role} · ${names[dialog.user.role]}`, to: `${dialog.role} · ${names[dialog.role]}` })}
          </p>
          <p className="sm mut">{t.ui.common.auditNote}</p>
        </ConfirmModal>
      )}
      {dialog?.kind === "deleteUser" && (
        <ConfirmModal danger title={m.deleteUserTitle} confirm={t.ui.common.delete} pending={delUser.isPending} onClose={close} onConfirm={() => delUser.mutate(dialog.user.id, { onSuccess: done(m.userDeleted), onError: userFail })}>
          <p className="sm mut">{fill(m.deleteUserBody, { name: dialog.user.displayName || dialog.user.username })}</p>
        </ConfirmModal>
      )}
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
    </SettingsFrame>
  );
}
