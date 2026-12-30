"use client";

/** 我的账号：名字、邮箱、等级；改密码（凭验证码或现在的密码，由后端说）；退出别处的登录；已连接的外部程序与怎么用 Claude 连 */
import { useI18n } from "@/i18n/context";
import { useHydrated } from "@/hooks/useHydrated";
import { useAuthStore } from "@/store/authStore";
import { useLoginHref } from "@/ui/hooks/useLoginHref";
import { Btn } from "@/ui/primitives/basic";
import { Card, CardBody, Empty, PageHeader } from "@/ui/primitives/layout";
import { useCrumbs } from "@/ui/shell/crumbs";
import { ChangePasswordCard } from "./_parts/ChangePasswordCard";
import { HowToConnectCard } from "./_parts/HowToConnectCard";
import { OtherLoginsCard } from "./_parts/OtherLoginsCard";
import { ProfileCard } from "./_parts/ProfileCard";
import { ProgramsCard } from "./_parts/ProgramsCard";

export default function AccountPage() {
  const { t } = useI18n();
  const a = t.ui.account;
  useCrumbs([{ label: a.title }]);
  const user = useAuthStore((s) => s.user);
  const account = useAuthStore((s) => s.account);
  const loginHref = useLoginHref();
  const hydrated = useHydrated(); // 登录态在 localStorage 里，水合之前不知道是谁
  return (
    <main className="content wide acct">
      <PageHeader className="c12" title={a.title} />
      {hydrated &&
        (user ? (
          <>
            <ProfileCard user={user} account={account} />
            {user.kind === "local" && <ChangePasswordCard user={user} by={account?.passwordBy} />}
            <ProgramsCard userId={user.id} />
            <HowToConnectCard userId={user.id} />
            {/* 会把别处的登录全部退掉：放最后 */}
            <OtherLoginsCard />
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
