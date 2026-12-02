"use client";

/**
 * 新界面的登录页（不在外壳里）。外部登录（OIDC）整页跳转；账号密码登录成功后回到 next（只认新界面里的站内地址）。
 */
import { Suspense, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useApplyLogin } from "@/hooks/useApplyLogin";
import { authProvidersQuery, loginMutation, oidcStartURL } from "@/queries/session";
import { loginFailure } from "@/lib/login-failure";
import { useAuthStore } from "@/store/authStore";
import { fill } from "@/ui/format/template";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { Field, Note } from "@/ui/primitives/layout";
import { Brand } from "@/ui/shell/Sidebar";
import { paths, safeReturnPath } from "@/ui/paths";

function LoginForm() {
  const { t } = useI18n();
  const l = t.ui.login;
  const router = useRouter();
  const next = safeReturnPath(useSearchParams().get("next"));
  const signedInAs = useAuthStore((s) => (s.token ? s.user?.displayName || s.user?.username || "" : ""));
  const providers = useQuery(authProvidersQuery(true)).data ?? [];
  const signIn = useMutation(loginMutation());
  const applyLogin = useApplyLogin();
  const [username, setUsername] = useState("");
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

  return (
    <main className="c12 login">
      <Brand />
      <section className="card pad">
        <h1>{l.title}</h1>
        <p className="mut sm">{l.desc}</p>
        {signedInAs && (
          <Note>
            {fill(l.signedIn, { name: signedInAs })} <UiLink href={next}>{l.goHome}</UiLink>
          </Note>
        )}
        {providers.map((p) => (
          <Btn key={p.id} variant="primary" onClick={() => window.location.assign(oidcStartURL(next))}>
            {fill(l.continueWith, { name: p.displayName })}
          </Btn>
        ))}
        {providers.length > 0 && (
          <div className="or">
            <span>{l.or}</span>
          </div>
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
        {signIn.isError && <LoginFailureNote error={signIn.error} />}
        <UiLink className="sm mut2 back" href={paths.home()}>{l.asGuest}</UiLink>
      </section>
    </main>
  );
}

export default function LoginPage() {
  return (
    <Suspense>
      <LoginForm />
    </Suspense>
  );
}

/** 登录失败：账号或密码不对时一并说锁定规则（规则来自后端） */
function LoginFailureNote({ error }: { error: unknown }) {
  const { t } = useI18n();
  const l = t.ui.login;
  const f = loginFailure(error);
  const text = f.kind === "wrong" && f.params.attempts ? fill(l.failures.wrongWithLock, f.params) : f.kind === "locked" ? fill(l.failures.locked, f.params) : l.failures[f.kind];
  return <Note tone="crit" icon="alert">{text}</Note>;
}
