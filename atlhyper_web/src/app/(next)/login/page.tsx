"use client";

/**
 * 登录页（不在外壳里）。外部登录整页跳转；账号密码登录成功后回到 next（只认站内地址）。已经登录的人不显示登录的办法。
 * 刚改过密码的先说改好了没有、退干净了没有，登录名填好；该回外部登录那边确认一次的，说清用哪一家。
 */
import { Suspense, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useApplyLogin } from "@/hooks/useApplyLogin";
import { useHydrated } from "@/hooks/useHydrated";
import { authProvidersQuery, loginMutation, externalLoginURL } from "@/queries/session";
import { accountFailure } from "@/lib/account-failure";
import { useAuthStore, type PasswordChange } from "@/store/authStore";
import type { AuthProvider } from "@/types/auth";
import { fill } from "@/ui/format/template";
import { AccountFailureNote } from "@/ui/account/AccountFailureNote";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Brand } from "@/ui/shell/Sidebar";
import { paths, safeReturnPath } from "@/ui/paths";

function LoginForm() {
  const { t } = useI18n();
  const l = t.ui.login;
  const router = useRouter();
  const next = safeReturnPath(useSearchParams().get("next"));
  const signedInAs = useAuthStore((s) => s.user?.name ?? "");
  const known = useQuery(authProvidersQuery()).data;
  const providers = known ?? [];
  const signIn = useMutation(loginMutation());
  const applyLogin = useApplyLogin();
  const passwordChange = useAuthStore((s) => s.passwordChange);
  const signInAgain = useAuthStore((s) => s.signInAgain);
  const askedFor = providers.find((p) => p.id === signInAgain?.provider);
  const [username, setUsername] = useState(passwordChange?.username ?? "");
  const [password, setPassword] = useState("");

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    signIn.mutate(
      { username, password },
      {
        onSuccess: (data) => {
          applyLogin(data);
          router.replace(next);
        },
      },
    );
  };

  // 登录态在 localStorage 里，水合之前不知道登没登录：先不画表单，免得已登录的人闪一下
  const hydrated = useHydrated();

  return (
    <main className="c12 login">
      <Brand />
      <section className="card pad">
        <h1>{l.title}</h1>
        {hydrated && signedInAs ? (
          <>
            <Note>{fill(l.signedIn, { name: signedInAs })}</Note>
            <Btn variant="primary" href={next}>{l.goOn}</Btn>
          </>
        ) : (
          <>
            {passwordChange && <PasswordChangeNote change={passwordChange} />}
            {/* 取到有哪几家之前先不说：不然那一家明明在，会先闪一下「去掉了」 */}
            {signInAgain && known && <Note icon="clock">{askedFor ? fill(l.signInAgain, { name: askedFor.displayName }) : l.signInAgainOtherWay}</Note>}
            {!passwordChange && !signInAgain && <p className="mut sm">{l.desc}</p>}
            {hydrated && (
              <>
                {providers.map((p) => (
                  <ExternalLoginButton key={p.id} provider={p} next={next} primary={!askedFor || askedFor === p} />
                ))}
                {providers.length > 0 && (
                  <>
                    <p className="xs mut2">{l.firstTime}</p>
                    <div className="or">
                      <span>{l.or}</span>
                    </div>
                  </>
                )}
                <form className="col" style={{ gap: 12 }} onSubmit={submit}>
                  <Field label={l.username}>
                    <input className="input" type="text" autoComplete="username" value={username} onChange={(e) => setUsername(e.target.value)} />
                  </Field>
                  <Field label={l.password}>
                    <input className="input" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
                  </Field>
                  <Btn type="submit" variant={providers.length > 0 ? "" : "primary"} disabled={signIn.isPending || !username || !password}>
                    {signIn.isPending ? t.ui.common.working : l.submit}
                  </Btn>
                </form>
                {signIn.isError && <AccountFailureNote error={signIn.error} wrong={l} extra={accountFailure(signIn.error).kind === "locked" && l.lockedHint} />}
                <p className="xs mut2">{l.forgot}</p>
                <UiLink className="sm mut2 back" href={paths.setPassword()}>{l.setupLink}</UiLink>
              </>
            )}
            <UiLink className="sm mut2 back" href={paths.home()}>{l.asGuest}</UiLink>
          </>
        )}
      </section>
    </main>
  );
}

/** 刚改过密码：改好了没有，以前的登录与外部程序退干净了没有 */
function PasswordChangeNote({ change }: { change: PasswordChange }) {
  const { t } = useI18n();
  const a = t.ui.account;
  if (change.outcome === "maybe") return <Note tone="warn" icon="alert">{a.changed.maybe}</Note>;
  return (
    <>
      <Note icon="check">{change.leftovers ? a.changed.leftovers : a.changed.done}</Note>
      {change.leftovers && <Note tone="warn" icon="alert">{a.sessionsKept.afterSignIn}</Note>}
    </>
  );
}

/** 用外部账号登录的按钮；暂时连不上那边时留着、点不了，写明原因 */
function ExternalLoginButton({ provider, next, primary }: { provider: AuthProvider; next: string; primary: boolean }) {
  const { t } = useI18n();
  const l = t.ui.login;
  return (
    <>
      <Btn variant={primary ? "primary" : ""} disabled={!provider.available} onClick={() => window.location.assign(externalLoginURL(provider.id, next))}>
        {fill(l.continueWith, { name: provider.displayName })}
      </Btn>
      {!provider.available && <Note tone="warn">{fill(l.unavailable, { name: provider.displayName })}</Note>}
    </>
  );
}

export default function LoginPage() {
  return (
    <Suspense>
      <LoginForm />
    </Suspense>
  );
}
