"use client";

/**
 * 设密码（不用登录，不在外壳里）。第一次来、忘了密码都是这一页：填邮箱收验证码，再设新密码，设好就登录进来。
 * 没配发信的安装凭管理员给的链接：登录名与码在 # 后面（浏览器不把它发给服务器），读到就从地址栏与历史记录里去掉。
 */
import { Suspense, useEffect, useState } from "react";
import { useSearchParams } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { mailedCodeStore } from "@/lib/login/mailed-code";
import { accountRulesQuery } from "@/queries/session";
import { UiLink } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { Brand } from "@/ui/shell/Sidebar";
import { LoadingLines } from "@/ui/states/LoadingLines";
import { paths, safeReturnPath } from "@/lib/paths";
import { ByLink } from "./_parts/ByLink";
import { ByMailedCode, SET_PASSWORD } from "./_parts/ByMailedCode";

/** 地址里带来的登录名与码；挂载时读一次，随后从地址栏抹掉 */
function readFragment() {
  const q = new URLSearchParams(typeof window === "undefined" ? "" : window.location.hash.slice(1));
  return { username: q.get("username") ?? "", code: q.get("code") ?? "" };
}

function SetPassword() {
  const { t } = useI18n();
  const s = t.ui.account.setup;
  const next = safeReturnPath(useSearchParams().get("next"));
  const [given] = useState(readFragment);
  const rules = useQuery(accountRulesQuery());
  // 能不能凭验证码，定下来就不再变：设好密码换了身份，查询会清空重取，那时页面上正说着没退干净的事。已经寄过了的（刷新了这一页）照样能填
  const [byCode, setByCode] = useState(() => (mailedCodeStore.read(SET_PASSWORD) ? true : null));
  if (byCode === null && !rules.isPending) setByCode(rules.data?.canMailCode ?? true);

  useEffect(() => {
    if (window.location.hash) window.history.replaceState(null, "", window.location.pathname + window.location.search);
  }, []);

  const content = () => {
    if (given.code) return <ByLink username={given.username} code={given.code} next={next} />;
    if (byCode === null) return <LoadingLines lines={3} />;
    if (byCode) return <ByMailedCode next={next} />;
    return (
      <>
        <Note tone="acc">{s.noMail}</Note>
        <UiLink className="sm mut2 back" href={paths.login(next)}>{s.backToLogin}</UiLink>
      </>
    );
  };

  return (
    <main className="c12 login">
      <Brand />
      <section className="card pad">
        <h1>{s.title}</h1>
        {content()}
      </section>
    </main>
  );
}

export default function SetPasswordPage() {
  return (
    <Suspense>
      <SetPassword />
    </Suspense>
  );
}
