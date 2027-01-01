"use client";

/**
 * 我是谁：邮箱、名字、等级，怎么登录。能改什么由后端给（account；还没取到时只看不改）。
 * 忘了密码、要换邮箱找谁，管理员自己与别的成员不一样：管理员的登录方式别的管理员动不了，要先降级
 */
import { useState } from "react";
import { useCan } from "@/hooks/useCan";
import { useI18n } from "@/i18n/context";
import { memberLabel } from "@/lib/members/member-label";
import type { OwnAccount, UserInfo } from "@/types/auth";
import { useProviderName } from "@/ui/account/useProviderName";
import { fill } from "@/lib/format/template";
import { Card, CardBody, Kv, Note } from "@/ui/primitives/layout";
import { AddEmail } from "./AddEmail";
import { RenameModal } from "./RenameModal";

export function ProfileCard({ user, account }: { user: UserInfo; account: OwnAccount | null }) {
  const { t } = useI18n();
  const a = t.ui.account;
  const names = t.ui.levels.names as Record<number, string>;
  const external = user.kind === "social";
  const provider = useProviderName(external)(user.upstream);
  const [renaming, setRenaming] = useState(false);
  const isAdmin = useCan()("user.manage");
  const unconfirmed = account?.emailUnconfirmed ?? false;
  const emailNote = external ? fill(a.emailByProvider, { name: provider }) : unconfirmed ? a.emailUnconfirmed : isAdmin ? a.emailOfAdmin : a.emailByAdmin;
  const note = (text: string) => <small className="mut2">{fill(t.ui.join.paren, { text })}</small>;
  return (
    <Card
      className={external ? "c12" : "c6"} // 旁边是改密码；用外部账号登录的没有那一张
      title={memberLabel(user).name}
      aside={<span>{external ? fill(a.withProvider, { name: provider }) : user.email && !unconfirmed ? a.withEmail : a.withUsername}</span>}
    >
      <CardBody>
        <div className="col" style={{ gap: 12 }}>
          <Kv
            rows={[
              ...(user.username ? [[a.username, <span className="mono" key="u">{user.username}</span>] as [string, React.ReactNode]] : []),
              [a.email, user.email ? <span key="e" className="brk">{user.email}{note(emailNote)}</span> : <span key="e" className="mut2">{a.noEmail}</span>],
              [
                a.name,
                <span key="n">
                  {user.displayName || <span className="mut2">{!user.username && user.email ? a.noNameShowsEmail : a.noName}</span>}{" "}
                  {account?.canRename && <button type="button" className="ed-link" onClick={() => setRenaming(true)}>{a.rename}</button>}
                </span>,
              ],
              [a.level, `${user.role} · ${names[user.role]}`],
            ]}
          />
          {external && <Note icon="info">{fill(a.managedElsewhere, { name: provider })}</Note>}
          {account?.canAddEmail && <AddEmail userId={user.id} unconfirmed={unconfirmed} suggested={account.suggestedEmail} />}
          {!external && account && !account.canAddEmail && (unconfirmed || !user.email) && <Note tone="warn" icon="alert">{unconfirmed ? a.addEmail.unconfirmedNoMail : isAdmin ? a.addEmail.whyNoMail : a.addEmail.whyNoMailForMember}</Note>}
        </div>
      </CardBody>
      {renaming && <RenameModal current={user.displayName} onClose={() => setRenaming(false)} />}
    </Card>
  );
}
