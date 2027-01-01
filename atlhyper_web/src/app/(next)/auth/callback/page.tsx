"use client";

/**
 * 外部登录回来落在的页面：地址固定为 /auth/callback（主控核对完身份后 302 到这里；在那边登记的回调是主控的接口，不是它）。
 * 结果在 URL 片段里：成功（登录已建在 HttpOnly Cookie 里）→ 用它换访问令牌 → 取当前主体与权限 → 回到 next；没进来 → 说原因（见 NotSignedIn）。
 */
import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useI18n } from "@/i18n/context";
import { useHydrated } from "@/hooks/useHydrated";
import { parseAuthCallbackFragment, type AuthCallbackResult } from "@/lib/login/auth-callback";
import { useAuthStore } from "@/store/authStore";
import { Brand } from "@/ui/shell/Sidebar";
import { safeReturnPath } from "@/lib/paths";
import { NotSignedIn } from "./_parts/NotSignedIn";

export default function AuthCallbackPage() {
  const { t } = useI18n();
  const router = useRouter();
  const handled = useRef(false);
  // 片段只在浏览器里读得到：挂载时读一次留在状态里（随后从地址栏抹掉）
  const [result] = useState<AuthCallbackResult | null>(() => (typeof window === "undefined" ? null : parseAuthCallbackFragment(window.location.hash)));
  // 成功了但换不到访问令牌（Cookie 没存上、服务端出错）：按 internal 说
  const [exchangeFailed, setExchangeFailed] = useState(false);
  // 服务端渲染与水合那一帧读不到片段，统一显示「处理中」
  const hydrated = useHydrated();
  const failure = hydrated && result?.kind === "error" ? result : exchangeFailed ? ({ kind: "error", reason: "internal", next: result?.next ?? "" } as const) : null;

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
      <section className="card pad">{failure ? <NotSignedIn failure={failure} /> : <p className="mut">{t.ui.login.callback.processing}</p>}</section>
    </main>
  );
}
