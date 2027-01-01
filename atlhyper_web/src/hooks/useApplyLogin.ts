"use client";

/**
 * 把登录结果写进会话：访问令牌进内存，用户进 authStore（刷新令牌已由浏览器存进 HttpOnly Cookie）。
 * 账号密码登录走这里，写法只有一份。
 */
import { useAuthStore } from "@/store/authStore";
import type { SessionData } from "@/lib/login/session-token";

export function useApplyLogin(): (data: SessionData) => void {
  return useAuthStore((s) => s.setSession);
}
