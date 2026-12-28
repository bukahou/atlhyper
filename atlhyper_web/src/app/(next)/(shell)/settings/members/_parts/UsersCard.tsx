"use client";

import { parseUserRole, type UserListItem, type UserRoleValue } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { ago, shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Switch } from "@/ui/primitives/basic";
import { Card, CardBody, Note } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LockedAction } from "@/ui/states/Locked";

export interface UserHandlers {
  onRole: (u: UserListItem, role: UserRoleValue) => void;
  onEnabled: (u: UserListItem, enabled: boolean) => void;
  onSetupCode: (u: UserListItem) => void;
  onEndLogins: (u: UserListItem) => void;
  onUnlock: (u: UserListItem) => void;
  onDelete: (u: UserListItem) => void;
}

export function UsersCard({ users, onlyExternalAdmins, levels, real, ...h }: { users: UserListItem[]; onlyExternalAdmins: boolean; levels: number[]; real: boolean } & UserHandlers) {
  const { t } = useI18n();
  const m = t.ui.members;
  const names = t.ui.levels.names as Record<number, string>;
  const now = useNow(60_000);
  return (
    <Card title={m.users} aside={<span>{fill(m.usersAside, { n: users.length })}</span>}>
      {onlyExternalAdmins && <CardBody><Note tone="warn" icon="alert">{m.onlyExternalAdmins}</Note></CardBody>}
      <Table
        label={m.users}
        columns={[
          { key: "user", header: m.colUser, width: "minmax(130px,1.1fr)" },
          { key: "login", header: m.colLogin, width: "minmax(104px,.8fr)" },
          { key: "level", header: m.colLevel, width: "minmax(112px,.8fr)" },
          { key: "enabled", header: m.colEnabled, width: "50px" },
          { key: "last", header: m.colLastLogin, width: "minmax(100px,.7fr)" },
          { key: "ops", header: "", width: "minmax(200px,1.3fr)", align: "right" },
        ]}
        rows={users.map((u) => {
          const pinned = u.lastActiveAdmin;
          return {
            key: String(u.id),
            cells: {
              user: (
                <span className="two">
                  <b>{u.name}</b>
                  {/* 第三方账号没有账号名：写它的邮箱（只有能管用户的人看得到这一页），再没有就写明没有 */}
                  {u.username ? <small className="mono">{u.username}</small> : <small>{u.email || m.noUsername}</small>}
                </span>
              ),
              login: u.kind === "social" ? (
                <span className="two">
                  <span>{m.loginSocial}</span>
                  <small className="mono">{u.upstream}</small>
                </span>
              ) : (
                <span className="two">
                  <span>{m.loginPassword}</span>
                  {!u.passwordSet && <small>{m.passwordNotSet}</small>}
                  {u.lockedUntil && <small style={{ color: "var(--warn)", whiteSpace: "normal" }}>{fill(m.lockedUntil, { time: shortDateTime(u.lockedUntil, now) })}</small>}
                </span>
              ),
              level: real ? (
                <select className="input sel" value={u.role} disabled={pinned} title={pinned ? m.lastAdminHint : undefined} aria-label={`${m.colLevel}: ${u.name}`} onChange={(e) => {
                  const role = parseUserRole(e.target.value);
                  if (role !== null) h.onRole(u, role);
                }}>
                  {levels.map((l) => <option key={l} value={l}>{`${l} · ${names[l]}`}</option>)}
                </select>
              ) : (
                <span className="chip">{`${u.role} · ${names[u.role]}`}</span>
              ),
              enabled: <Switch on={u.status === 1} label={u.status === 1 ? t.ui.common.enabled : t.ui.common.disabled} disabled={pinned} onChange={real && !pinned ? (v) => h.onEnabled(u, v) : undefined} />,
              last: <span className="mut2">{u.lastLoginAt ? ago(u.lastLoginAt, now, t.ui.time.ago) : m.neverLoggedIn}</span>,
              ops: <UserOps user={u} real={real} {...h} />,
            },
          };
        })}
      />
    </Card>
  );
}

/** 一行右边能做的：锁着的能解开；能给设定码的给（没设过密码的、要重置的）；用外部账号登录的能退出他的登录；删除 */
function UserOps({ user: u, real, ...h }: { user: UserListItem; real: boolean } & UserHandlers) {
  const { t } = useI18n();
  const m = t.ui.members;
  const setup = u.passwordSet ? m.resetPassword : m.giveSetupCode;
  return (
    <span className="row wrap end">
      {u.lockedUntil && (real ? <Btn small onClick={() => h.onUnlock(u)}>{m.unlock}</Btn> : <LockedAction need="user.manage">{m.unlock}</LockedAction>)}
      {u.canIssueSetupCode && (real ? <Btn small onClick={() => h.onSetupCode(u)}>{setup}</Btn> : <LockedAction need="user.manage">{setup}</LockedAction>)}
      {u.canEndLogins && (real ? <Btn small onClick={() => h.onEndLogins(u)}>{m.endLogins}</Btn> : <LockedAction need="user.manage">{m.endLogins}</LockedAction>)}
      {u.lastActiveAdmin ? (
        <span className="xs mut2" title={m.lastAdminHint}>{m.lastAdmin}</span>
      ) : real ? (
        <Btn small variant="ghost" onClick={() => h.onDelete(u)}>{t.ui.common.delete}</Btn>
      ) : (
        <LockedAction need="user.manage">{t.ui.common.delete}</LockedAction>
      )}
    </span>
  );
}
