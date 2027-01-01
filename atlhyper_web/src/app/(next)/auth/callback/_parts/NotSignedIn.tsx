"use client";

/**
 * 用外部账号没登录上：为什么、接下来怎么办。登录本身是对的、只是名单不放的几种，另写明用的是哪个账号（不在地址里，向主控取一次）；
 * 这个邮箱当时是用别的办法注册的，直接给那种办法的入口。
 */
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { knowsAccount, type AuthCallbackResult } from "@/lib/login/auth-callback";
import { authProvidersQuery, externalLoginURL, refusedAccountQuery } from "@/queries/session";
import { fill } from "@/lib/format/template";
import { Btn, UiLink } from "@/ui/primitives/basic";
import { Kv, Note } from "@/ui/primitives/layout";
import { paths } from "@/lib/paths";

export function NotSignedIn({ failure: { reason, next, registeredWith } }: { failure: Extract<AuthCallbackResult, { kind: "error" }> }) {
  const { t } = useI18n();
  const c = t.ui.login.callback;
  const listRefused = knowsAccount(reason);
  const who = useQuery(refusedAccountQuery(listRefused));
  const providers = useQuery({ ...authProvidersQuery(), enabled: registeredWith !== undefined });
  const registered = providers.data?.find((p) => p.id === registeredWith);
  const registeredName = registered?.displayName ?? registeredWith ?? "";
  const asking = (listRefused && who.isPending) || (registeredWith !== undefined && providers.isPending);

  const { name = "", email = "", provider = "" } = who.data ?? {};
  const account = [name, email].filter(Boolean).join(" · ");
  const another = reason === "registered_with_external" && provider !== "" && provider === registeredName;
  const which = (words: { named: string; any: string }, name: string) => (name ? fill(words.named, { name }) : words.any);
  const text = fill(another ? c.registeredWithAnother : c.errors[reason], { provider, account: which(c.account, provider), registered: which(c.registeredAccount, registeredName) });

  if (asking) return <p className="mut">{c.processing}</p>; // 那一句里要写是哪一家
  return (
    <>
      <h1>{c.failed}</h1>
      <Note tone={listRefused ? "warn" : "crit"} icon="alert">{text}</Note>
      {who.data && <Kv rows={[[c.whichAccount, <span key="who" className="brk">{account ? account + fill(t.ui.join.paren, { text: provider }) : provider}</span>]]} />}
      {registered?.available ? (
        <Btn variant="primary" onClick={() => window.location.assign(externalLoginURL(registered.id, next))}>{fill(t.ui.login.continueWith, { name: registered.displayName })}</Btn>
      ) : (
        <Btn variant="primary" href={paths.login(next)}>{reason === "registered_with_password" ? c.withPassword : listRefused ? c.otherAccount : c.tryAgain}</Btn>
      )}
      <UiLink className="sm mut2 back" href={paths.home()}>{c.backHome}</UiLink>
    </>
  );
}
