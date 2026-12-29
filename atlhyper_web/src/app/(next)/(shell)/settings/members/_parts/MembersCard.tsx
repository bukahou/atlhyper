"use client";

/**
 * 成员名单：一行一个人，谁能进来只看它。能对谁做什么由后端给（actions），这里照着画：等级与启用在行里直接改，其余的在「⋯」里。
 */
import { parseUserRole, type MemberAction, type MemberListItem, type UserRoleValue } from "@/types/auth";
import { useI18n } from "@/i18n/context";
import { memberLabel } from "@/lib/member-label";
import { useAuthStore } from "@/store/authStore";
import { useProviderName } from "@/ui/account/useProviderName";
import { fill } from "@/ui/format/template";
import { ago, shortDate, shortDateTime } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Switch, Tag } from "@/ui/primitives/basic";
import { Card, CardBody, Note } from "@/ui/primitives/layout";
import { Table } from "@/ui/primitives/table";
import { LockedAction } from "@/ui/states/Locked";
import { MemberMenu, type MenuAction } from "./MemberMenu";

export interface MemberHandlers {
  onAdd: () => void;
  onRole: (m: MemberListItem, role: UserRoleValue) => void;
  onEnabled: (m: MemberListItem, enabled: boolean) => void;
  onAction: (m: MemberListItem, action: MenuAction) => void;
}

interface Props extends MemberHandlers {
  members: MemberListItem[];
  onlyExternalAdmins: boolean;
  levels: number[];
  real: boolean;
}

export function MembersCard({ members, onlyExternalAdmins, levels, real, onAdd, onRole, onEnabled, onAction }: Props) {
  const { t } = useI18n();
  const m = t.ui.members;
  const names = t.ui.levels.names as Record<number, string>;
  const now = useNow(60_000);
  const selfId = useAuthStore((s) => s.user?.id);
  const levelName = (level: number) => `${level} · ${names[level]}`;
  return (
    <Card
      className="members"
      title={m.members}
      aside={
        <span className="row">
          <span>{fill(m.membersAside, { n: members.length })}</span>
          {real ? <Btn small variant="primary" icon="plus" onClick={onAdd}>{m.addMembers}</Btn> : <LockedAction need="user.manage">{m.addMembers}</LockedAction>}
        </span>
      }
    >
      {onlyExternalAdmins && <CardBody><Note tone="warn" icon="alert">{m.onlyExternalAdmins}</Note></CardBody>}
      <Table
        label={m.members}
        columns={[
          { key: "member", header: m.colMember, width: "minmax(170px,1.5fr)" },
          { key: "login", header: m.colLogin, width: "minmax(130px,1.1fr)" },
          { key: "level", header: m.colLevel, width: "minmax(112px,.7fr)" },
          { key: "enabled", header: m.colEnabled, width: "50px" },
          { key: "last", header: m.colLastLogin, width: "minmax(90px,.6fr)" },
          { key: "ops", header: "", width: "44px", align: "right" },
        ]}
        rows={members.map((x) => {
          const can = (action: MemberAction) => x.actions.includes(action);
          const { name, titledByEmail } = memberLabel(x);
          const enabled = x.status === 1;
          const self = real && x.id === selfId;
          const pinned = x.lastActiveAdmin ? m.lastAdminHint : undefined;
          return {
            key: String(x.id),
            dim: !enabled,
            cells: {
              member: (
                <span className="two">
                  <b>{self ? fill(m.you, { name }) : name}</b>
                  {titledByEmail ? (
                    <small>{fill(x.addedBy ? m.addedBy : m.addedOn, { who: x.addedBy ?? "", date: shortDate(x.createdAt, now) })}</small>
                  ) : (
                    <small className={x.email ? "mono" : undefined}>{x.email || m.noEmail}</small>
                  )}
                </span>
              ),
              login: <HowTheySignIn member={x} now={now} />,
              level: real ? (
                <select
                  className="input sel"
                  value={x.role}
                  disabled={!can("change_role")}
                  title={can("change_role") ? undefined : pinned}
                  aria-label={`${m.colLevel}: ${name}`}
                  onChange={(e) => {
                    const role = parseUserRole(e.target.value);
                    if (role !== null) onRole(x, role);
                  }}
                >
                  {levels.map((l) => <option key={l} value={l}>{levelName(l)}</option>)}
                </select>
              ) : (
                <span className="chip">{levelName(x.role)}</span>
              ),
              enabled: (
                <span title={can(enabled ? "disable" : "enable") ? undefined : (pinned ?? (self ? m.selfHint : undefined))}>
                  <Switch on={enabled} label={`${enabled ? t.ui.common.enabled : t.ui.common.disabled}: ${name}`} disabled={!can(enabled ? "disable" : "enable")} onChange={real ? (v) => onEnabled(x, v) : undefined} />
                </span>
              ),
              last: x.lastLoginAt ? <span className="mut2">{ago(x.lastLoginAt, now, t.ui.time.ago)}</span> : <span className="mut2" title={m.neverSignedIn}>—</span>,
              ops: real ? <MemberMenu member={x} name={name} self={self} onAction={(action) => onAction(x, action)} /> : <LockedAction need="user.manage">⋯</LockedAction>,
            },
          };
        })}
      />
    </Card>
  );
}

/** 登录方式一栏：用哪种、账号名是什么、什么时候注册的；还没注册的、收不到验证码的、进不来的、锁着的写出来 */
function HowTheySignIn({ member: x, now }: { member: MemberListItem; now: Date }) {
  const { t } = useI18n();
  const m = t.ui.members;
  const providerName = useProviderName();
  if (!x.registeredAt) return <Tag line>{m.notRegistered}</Tag>;
  const external = x.kind === "social";
  const unconfirmed = x.signInIssue === "email_unconfirmed";
  // 这一格最多四行，每行都要放得下：缘由鼠标停上去看
  const noCode = unconfirmed ? { text: m.emailUnconfirmed, why: m.emailUnconfirmedWhy } : !external && !x.email ? { text: m.noCodeByMail, why: m.noCodeByMailWhy } : null;
  const shutOut = x.signInIssue === "email_changed" ? fill(m.emailChanged, { provider: providerName(x.upstream) }) : x.signInIssue === "provider_removed" ? m.providerRemoved : null;
  return (
    <span className="two">
      <span>{external ? providerName(x.upstream) : x.email && !unconfirmed ? m.loginEmail : m.loginUsername}</span>
      {!external && x.username && <small className="brk">{fill(m.usernameIs, { name: x.username })}</small>}
      {shutOut ? <small className="warn">{shutOut}</small> : noCode ? <small title={noCode.why}>{noCode.text}</small> : <small>{fill(m.registeredOn, { date: shortDate(x.registeredAt, now) })}</small>}
      {x.lockedUntil && <small className="warn">{fill(m.lockedUntil, { time: shortDateTime(x.lockedUntil, now) })}</small>}
    </span>
  );
}
