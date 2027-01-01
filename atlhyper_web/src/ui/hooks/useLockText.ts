"use client";

/**
 * 锁定占位与带锁按钮的文案：「要什么等级才能看 / 做」。
 * 等级由后端的完整权限表算出（GET /api/v2/auth/permissions），前端不另存一份权限表。
 */
import { useQuery } from "@tanstack/react-query";
import { permissionTableQuery } from "@/queries/admin";
import { useI18n } from "@/i18n/context";
import { useAuthStore } from "@/store/authStore";
import type { Permission } from "@/types/auth";
import { fill } from "@/lib/format/template";

export interface LockText {
  title: string; // 「要『运维』权限才能看」
  hint: string; // 登录 / 联系管理员
  need: string; // 「运维」权限：写进句子里用（要{need}才能看）
  loggedIn: boolean;
}

export function useLockText(perm: Permission, verb: "see" | "do" = "see"): LockText {
  const { t } = useI18n();
  const table = useQuery(permissionTableQuery());
  const loggedIn = useAuthStore((s) => s.user !== null);
  const minLevel = table.data?.rows.find((p) => p.permission === perm)?.minLevel;
  const levelName = minLevel !== undefined ? t.ui.levels.names[minLevel as 0 | 1 | 2 | 3] : undefined;
  const s = t.ui.states;
  const title = levelName
    ? fill(verb === "see" ? s.lockedNeedSee : s.lockedNeedDo, { level: levelName })
    : verb === "see" ? s.lockedSee : s.lockedDo;
  const need = levelName ? fill(s.needLevel, { level: levelName }) : s.needHigher;
  return { title, need, hint: loggedIn ? s.lockedAskAdmin : s.lockedLogin, loggedIn };
}
