"use client";

import { useEffect } from "react";
import { onSessionExpired } from "@/api/session";

/** 登录过期（换不到新令牌，已回到访客）时调一次 onExpired；在根部挂一次 */
export function useSessionExpiry(onExpired: () => void) {
  useEffect(() => onSessionExpired(onExpired), [onExpired]);
}
