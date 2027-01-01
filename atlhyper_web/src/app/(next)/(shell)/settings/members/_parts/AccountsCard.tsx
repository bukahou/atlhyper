"use client";

import { useQuery } from "@tanstack/react-query";
import type { ServiceAccountView } from "@/api/service-accounts";
import { useI18n } from "@/i18n/context";
import { ownProgramsQuery } from "@/queries/programs";
import { useAuthStore } from "@/store/authStore";
import { fill } from "@/lib/format/template";
import { ago, shortDateTime } from "@/lib/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { Btn, Dot, Tag } from "@/ui/primitives/basic";
import { Hint } from "@/ui/primitives/Hint";
import { Card } from "@/ui/primitives/layout";
import { Icon } from "@/ui/primitives/icons";
import { LockedAction } from "@/ui/states/Locked";

export interface AccountHandlers {
  onAdd: () => void;
  onIssue: (a: ServiceAccountView) => void;
  onEdit: (a: ServiceAccountView) => void;
  onEnabled: (a: ServiceAccountView, enabled: boolean) => void;
  onDelete: (a: ServiceAccountView) => void;
  onRevoke: (a: ServiceAccountView, tokenId: number) => void;
}

export function AccountsCard({ accounts, maxLevel, maxActiveTokens, real, ...h }: { accounts: ServiceAccountView[]; maxLevel: number; maxActiveTokens: number; real: boolean } & AccountHandlers) {
  const { t } = useI18n();
  const m = t.ui.members;
  const s = t.serviceAccounts;
  const names = t.ui.levels.names as Record<number, string>;
  const now = useNow(60_000);
  const userId = useAuthStore((st) => st.user?.id);
  const entry = useQuery(ownProgramsQuery(real ? userId : undefined)).data; // 令牌用在哪个地址，与「我的账号」里写的同一份
  const statusText = { active: s.statusActive, expired: s.statusExpired, revoked: s.statusRevoked } as const;
  return (
    <Card title={m.accounts} aside={
        <>
          {real ? <Btn small icon="plus" onClick={h.onAdd}>{m.newServiceAccount}</Btn> : <LockedAction need="user.manage">{m.newServiceAccount}</LockedAction>}
          <Hint>{fill(m.accountsAside, { level: `${maxLevel} · ${names[maxLevel]}` })}</Hint>
        </>
      }>
      {entry && <p className="card-bd sm mut">{entry.enabled ? fill(t.ui.programs.serviceAccounts.endpoint, { url: entry.endpoint }) : t.ui.programs.serviceAccounts.off}</p>}
      {accounts.length === 0 ? (
        <div className="empty">{s.empty}{t.ui.join.stop + t.ui.join.sentence}{s.emptyHint}</div>
      ) : (
        <div className="sa">
          {accounts.map((a) => {
            const active = a.tokens.filter((tk) => tk.status === "active");
            return (
              <div className="sa-card" key={a.id}>
                <div className="row">
                  <span className="nm">
                    <Dot tone={a.enabled ? "ok" : ""} />
                    <b>{a.name}</b>
                  </span>
                  <span className="end">
                    <Tag line>{`${a.role} · ${names[a.role]}`}</Tag>
                  </span>
                </div>
                {a.displayName && <p className="sm mut2">{a.displayName}</p>}
                <p className="sm">
                  <Icon name="key" /> {active.length > 0 ? fill(m.activeTokens, { n: active.length }) : s.noTokens}
                  {" · "}
                  {a.lastUsedAt ? fill(m.tokenUsed, { time: ago(a.lastUsedAt, now, t.ui.time.ago) }) : m.tokenNeverUsed}
                </p>
                {a.tokens.map((tk) => (
                  <div className="row xs" key={tk.id}>
                    <span className="grow mut">
                      <b className="w5">{tk.name}</b> <span className="mono">{`${tk.tokenPrefix}…`}</span>
                      {" · "}
                      {tk.expiresAt ? fill(m.tokenExpires, { date: shortDateTime(tk.expiresAt, now) }) : s.tokenNeverExpires}
                    </span>
                    <Tag tone={tk.status === "active" ? "ok" : ""}>{statusText[tk.status]}</Tag>
                    {tk.status === "active" && (real ? <Btn small variant="ghost" onClick={() => h.onRevoke(a, tk.id)}>{s.revokeToken}</Btn> : <LockedAction need="user.manage">{s.revokeToken}</LockedAction>)}
                  </div>
                ))}
                <div className="row wrap">
                  {real ? (
                    <>
                      <Btn small onClick={() => h.onIssue(a)} disabled={!a.canIssueToken} title={a.canIssueToken ? undefined : fill(s.tokenLimitReached, { max: maxActiveTokens })}>{s.issueToken}</Btn>
                      <Btn small onClick={() => h.onEdit(a)}>{t.ui.common.edit}</Btn>
                      <Btn small onClick={() => h.onEnabled(a, !a.enabled)}>{a.enabled ? m.disable : m.enable}</Btn>
                      <span className="end"><Btn small variant="ghost" onClick={() => h.onDelete(a)}>{t.ui.common.delete}</Btn></span>
                    </>
                  ) : (
                    <>
                      <LockedAction need="user.manage">{s.issueToken}</LockedAction>
                      <LockedAction need="user.manage">{t.ui.common.edit}</LockedAction>
                      <LockedAction need="user.manage">{a.enabled ? m.disable : m.enable}</LockedAction>
                      <LockedAction need="user.manage">{t.ui.common.delete}</LockedAction>
                    </>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </Card>
  );
}
