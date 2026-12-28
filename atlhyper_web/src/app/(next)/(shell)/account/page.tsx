"use client";

/** 我的账号：名字、登录方式、等级；退出别处的登录；已连接的外部程序与怎么用 Claude 连；用密码登录的在这里改密码，用外部账号登录的写明密码在那边管 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useHydrated } from "@/hooks/useHydrated";
import { authProvidersQuery } from "@/queries/session";
import { useAuthStore } from "@/store/authStore";
import type { UserInfo } from "@/types/auth";
import { fill } from "@/ui/format/template";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { Btn } from "@/ui/primitives/basic";
import { Card, CardBody, Empty, Kv, Note, PageHeader } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { ChangePasswordCard } from "./_parts/ChangePasswordCard";
import { HowToConnectCard } from "./_parts/HowToConnectCard";
import { OtherLoginsCard } from "./_parts/OtherLoginsCard";
import { ProgramsCard } from "./_parts/ProgramsCard";

export default function AccountPage() {
  const { t } = useI18n();
  const a = t.ui.account;
  useCrumbs([{ label: a.title }]);
  const user = useAuthStore((s) => s.user);
  const loginHref = useLoginHref();
  const hydrated = useHydrated(); // 登录态在 localStorage 里，水合之前不知道是谁
  return (
    <main className="content">
      <PageHeader className="c12" title={a.title} />
      {hydrated &&
        (user ? (
          <>
            <Profile user={user} />
            {user.kind === "local" && <ChangePasswordCard username={user.username} />}
            <OtherLoginsCard />
            <ProgramsCard userId={user.id} />
            <HowToConnectCard userId={user.id} />
          </>
        ) : (
          <Card className="c12">
            <Empty>{a.notSignedIn}</Empty>
            <CardBody><Btn variant="primary" href={loginHref}>{a.signIn}</Btn></CardBody>
          </Card>
        ))}
    </main>
  );
}

function Profile({ user }: { user: UserInfo }) {
  const { t } = useI18n();
  const a = t.ui.account;
  const names = t.ui.levels.names as Record<number, string>;
  const social = user.kind === "social";
  const providers = useQuery({ ...authProvidersQuery(), enabled: social }).data;
  const provider = providers?.find((p) => p.id === user.upstream)?.displayName ?? user.upstream ?? "";
  return (
    <Card className="c12" title={user.name}>
      <CardBody>
        <Kv
          rows={[
            ...(user.username ? [[a.username, <span className="mono" key="u">{user.username}</span>] as [string, React.ReactNode]] : []),
            [a.signsInWith, social ? fill(a.withProvider, { name: provider }) : a.withPassword],
            [a.level, `${user.role} · ${names[user.role]}`],
            ...(user.email ? [[a.email, user.email] as [string, React.ReactNode]] : []),
          ]}
        />
        {social && <Note>{fill(a.managedElsewhere, { name: provider })}</Note>}
      </CardBody>
    </Card>
  );
}
