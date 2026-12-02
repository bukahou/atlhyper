"use client";

/**
 * 外部身份（OIDC）登录的回跳页：地址固定为 /auth/callback（主控换完票后 302 到这里，IdP 那边登记的回调不变）。
 * token / 错误码在 URL 片段里：成功 → 存 token → 取当前主体与权限 → 抹掉片段 → 回到 next；失败 → 说原因。
 */
import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useI18n } from "@/i18n/context";
import { useHydrated } from "@/hooks/useHydrated";
import { parseAuthCallbackFragment, type AuthCallbackResult } from "@/lib/auth-callback";
import { useAuthStore } from "@/store/authStore";
import { Btn } from "@/ui/primitives/basic";
import { Note } from "@/ui/primitives/layout";
import { Brand } from "@/ui/shell/Sidebar";
import { paths, safeReturnPath } from "@/ui/paths";

export default function AuthCallbackPage() {
  const { t } = useI18n();
  const c = t.ui.login.callback;
  const router = useRouter();
  const handled = useRef(false);
  // 片段只在浏览器里读得到：挂载时读一次留在状态里（随后从地址栏抹掉）
  const [result] = useState<AuthCallbackResult | null>(() => (typeof window === "undefined" ? null : parseAuthCallbackFragment(window.location.hash)));
  // 服务端渲染与水合那一帧读不到片段，统一显示「处理中」
  const hydrated = useHydrated();
  const reason = hydrated && result?.kind === "error" ? result.reason : null;

  useEffect(() => {
    if (handled.current || result === null) return;
    handled.current = true;
    // 片段里有 token：读完立刻从地址栏和历史记录里抹掉
    window.history.replaceState(null, "", window.location.pathname);
    if (result.kind === "error") return;
    const { setToken, refreshMe } = useAuthStore.getState();
    setToken(result.token);
    void refreshMe().then(() => router.replace(safeReturnPath(result.next)));
  }, [router, result]);

  return (
    <main className="c12 login">
      <Brand />
      <section className="card pad">
        {reason ? (
          <>
            <h1>{c.failed}</h1>
            <Note tone="crit" icon="alert">{c.errors[reason] ?? c.errors.application}</Note>
            <span className="row wrap">
              <Btn variant="primary" href={paths.login()}>{c.tryAgain}</Btn>
              <Btn href={paths.home()}>{c.backHome}</Btn>
            </span>
          </>
        ) : (
          <p className="mut">{c.processing}</p>
        )}
      </section>
    </main>
  );
}
