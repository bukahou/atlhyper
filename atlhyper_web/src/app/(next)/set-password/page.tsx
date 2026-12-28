"use client";

/**
 * 凭管理员转交的设定码设密码（不用登录，不在外壳里）。管理员给的地址把登录名与码放在 # 后面（浏览器不把它发给服务器）：
 * 读到就从地址栏与历史记录里去掉，填进表单，⛔ 不自动提交 —— 聊天软件会预先打开链接，一打开就用掉的话本人就用不了了。
 */
import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useApplyLogin } from "@/hooks/useApplyLogin";
import { useHydrated } from "@/hooks/useHydrated";
import { accountFailure } from "@/lib/account-failure";
import { acceptSetupCodeMutation, accountRulesQuery } from "@/queries/session";
import { useAuthStore } from "@/store/authStore";
import { AccountFailureNote } from "@/ui/account/AccountFailureNote";
import { NewPasswordFields, samePassword } from "@/ui/account/NewPasswordFields";
import { PasswordLeftovers } from "@/ui/account/PasswordLeftovers";
import { fill } from "@/ui/format/template";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Brand } from "@/ui/shell/Sidebar";
import { paths } from "@/ui/paths";

/** 地址里带来的登录名与码；挂载时读一次，随后从地址栏抹掉 */
function readFragment() {
  const q = new URLSearchParams(typeof window === "undefined" ? "" : window.location.hash.slice(1));
  return { username: q.get("username") ?? "", code: q.get("code") ?? "" };
}

export default function SetPasswordPage() {
  const { t } = useI18n();
  const a = t.ui.account;
  const s = a.setup;
  const router = useRouter();
  const [given] = useState(readFragment);
  const [username, setUsername] = useState(given.username);
  const [code, setCode] = useState(given.code);
  const [password, setPassword] = useState({ next: "", again: "" });
  const rules = useQuery(accountRulesQuery()).data;
  const accept = useMutation(acceptSetupCodeMutation());
  const applyLogin = useApplyLogin();
  const signedInAs = useAuthStore((st) => st.user);
  // 有一次交上去没收到回答：那一次可能已经设好了，之后说「码不对」多半就是这个原因
  const [unanswered, setUnanswered] = useState(false);
  // 静态页面在服务端画不出片段里的内容：水合之后再画表单
  const hydrated = useHydrated();

  useEffect(() => {
    if (window.location.hash) window.history.replaceState(null, "", window.location.pathname);
  }, []);

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    accept.mutate(
      { username: username.trim(), code: code.trim(), password: password.next },
      {
        onSuccess: ({ session, sessionsKept, programsKept }) => {
          if (!session) return;
          applyLogin(session);
          if (!sessionsKept && !programsKept) router.replace(paths.home()); // 没做干净的留在这一页说，做完了再走
        },
        onError: (error) => {
          if (accountFailure(error).kind === "noAnswer") setUnanswered(true);
        },
      },
    );
  };
  const failed = accept.isError ? accountFailure(accept.error).kind : null;
  const maybeDone = failed === "noAnswer" || (unanswered && failed === "codeInvalid");

  return (
    <main className="c12 login">
      <Brand />
      <section className="card pad">
        <h1>{s.title}</h1>
        {accept.isSuccess && (accept.data.session === null || accept.data.sessionsKept || accept.data.programsKept) ? (
          <>
            <Note icon="check">{accept.data.session ? s.done : s.done + t.ui.join.sentence + a.changedSignInAgain}</Note>
            {accept.data.session ? (
              <PasswordLeftovers sessionsKept={accept.data.sessionsKept} programsKept={accept.data.programsKept} />
            ) : (
              (accept.data.sessionsKept || accept.data.programsKept) && <Note tone="warn" icon="alert">{a.sessionsKept.afterSignIn}</Note>
            )}
            <Btn variant={accept.data.session ? "" : "primary"} href={accept.data.session ? paths.home() : paths.login()}>{accept.data.session ? t.ui.login.callback.backHome : a.signIn}</Btn>
          </>
        ) : (
          hydrated && (
            <>
              {rules && <p className="mut sm">{fill(s.desc, { hours: rules.setupCodeHours })}</p>}
              <form className="col" style={{ gap: 12 }} onSubmit={submit}>
                <Field label={a.username}>
                  <input className="input mono" type="text" autoComplete="username" value={username} onChange={(e) => setUsername(e.target.value)} />
                </Field>
                <Field label={s.code}>
                  <input className="input mono" type="text" autoComplete="off" spellCheck={false} value={code} onChange={(e) => setCode(e.target.value)} />
                </Field>
                <NewPasswordFields draft={password} onChange={setPassword} />
                {signedInAs && signedInAs.username !== username.trim() && <Note tone="warn">{fill(s.otherSignedIn, { name: signedInAs.name })}</Note>}
                <Btn type="submit" variant="primary" disabled={accept.isPending || accept.isSuccess || !username.trim() || !code.trim() || !samePassword(password)}>
                  {accept.isPending ? t.ui.common.working : s.submit}
                </Btn>
              </form>
              {accept.isError && (
                <AccountFailureNote error={accept.error} extra={maybeDone && <>{a.maybeDone + t.ui.join.sentence}<UiLink href={paths.login()}>{a.signIn}</UiLink></>} />
              )}
              <UiLink className="sm mut2 back" href={paths.login()}>{s.backToLogin}</UiLink>
            </>
          )
        )}
      </section>
    </main>
  );
}
