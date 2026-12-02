"use client";

import { useEffect } from "react";
import { authErrorManager } from "@/api/request";
import { watchSessionExpiry } from "@/lib/session-expiry";
import { useAuthStore } from "@/store/authStore";

/** 登录过期时调一次 onExpired（规则见 watchSessionExpiry）；在根部挂一次 */
export function useSessionExpiry(onExpired: () => void) {
  useEffect(
    () =>
      watchSessionExpiry({
        subscribe: (l) => authErrorManager.subscribe(l),
        isLoggedIn: () => !!useAuthStore.getState().token,
        refresh: () => useAuthStore.getState().refreshMe(),
        onExpired,
      }),
    [onExpired],
  );
}
