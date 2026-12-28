"use client";

/**
 * 外部登录回来落在的页面：地址固定为 /auth/callback（主控核对完身份后 302 到这里；在那边登记的回调是主控的接口，不是它）。
 * 结果在 URL 片段里：成功（登录已建在 HttpOnly Cookie 里）→ 用它换访问令牌 → 取当前主体与权限 → 回到 next；没进来 → 说原因，
 * 等批准、没有通过的另写明用的是哪个账号（不在地址里，向主控取一次）。
 */
import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useQuery } from "@tanstack/react-query";
import { useI18n } from "@/i18n/context";
import { useHydrated } from "@/hooks/useHydrated";
import { heldForApproval, parseAuthCallbackFragment, type AuthCallbackResult } from "@/lib/auth-callback";
import { refusedAccountQuery } from "@/queries/session";
import { useAuthStore } from "@/store/authStore";
import { Btn } from "@/ui/primitives/basic";
import { Kv, Note } from "@/ui/primitives/layout";
import { Brand } from "@/ui/shell/Sidebar";
import { paths, safeReturnPath } from "@/ui/paths";

/** 名字与邮箱都写上；两样都没有时写是哪一家的 */
function WhichAccount({ name, email, provider }: { name: string; email: string; provider: string }) {
  return (
    <span className="two">
      <b>{name || email || provider}</b>
      {name && email && <small>{email}</small>}
    </span>
  );
}

export default function AuthCallbackPage() {
  const { t } = useI18n();
  const c = t.ui.login.callback;
  const router = useRouter();
  const handled = useRef(false);
  // 片段只在浏览器里读得到：挂载时读一次留在状态里（随后从地址栏抹掉）
  const [result] = useState<AuthCallbackResult | null>(() => (typeof window === "undefined" ? null : parseAuthCallbackFragment(window.location.hash)));
  // 成功了但换不到访问令牌（Cookie 没存上、服务端出错）：按 internal 说
  const [exchangeFailed, setExchangeFailed] = useState(false);
  // 服务端渲染与水合那一帧读不到片段，统一显示「处理中」
  const hydrated = useHydrated();
  const reason = hydrated && result?.kind === "error" ? result.reason : exchangeFailed ? "internal" : null;

  const who = useQuery(refusedAccountQuery(reason !== null && heldForApproval(reason)));

  useEffect(() => {
    if (handled.current || result === null) return;
    handled.current = true;
    // 读完立刻从地址栏和历史记录里抹掉片段
    window.history.replaceState(null, "", window.location.pathname);
    if (result.kind === "error") return;
    void useAuthStore
      .getState()
      .completeExternalLogin()
      .then((ok) => (ok ? router.replace(safeReturnPath(result.next)) : setExchangeFailed(true)));
  }, [router, result]);

  return (
    <main className="c12 login">
      <Brand />
      <section className="card pad">
        {reason ? (
          <>
            <h1>{c.titles[reason] ?? c.failed}</h1>
            {reason === "applied" || reason === "awaiting_approval" ? <Note icon="clock">{c.errors[reason]}</Note> : <Note tone="crit" icon="alert">{c.errors[reason]}</Note>}
            {who.data && <Kv rows={[[c.whichAccount, <WhichAccount key="who" {...who.data} />]]} />}
            <span className="row wrap">
              {/* 等批准、没有通过的，马上再登一次没有用：先给不登录也看得到的地方 */}
              {heldForApproval(reason) && <Btn variant="primary" href={paths.home()}>{c.backHome}</Btn>}
              <Btn variant={heldForApproval(reason) ? "" : "primary"} href={paths.login(result?.next)}>{c.tryAgain}</Btn>
              {!heldForApproval(reason) && <Btn href={paths.home()}>{c.backHome}</Btn>}
            </span>
          </>
        ) : (
          <p className="mut">{c.processing}</p>
        )}
      </section>
    </main>
  );
}
