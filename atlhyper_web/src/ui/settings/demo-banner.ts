/**
 * 设置各页没权限时顶上的演示数据横幅：说这一页要哪一级（等级名由后端权限表算出，见 useLockText），
 * 没登录的给「登录」，已登录但等级不够的请管理员开通（⛔ 不把已登录的人带去登录页）。
 */
import type { Permission } from "@/types/auth";
import type { SettingsSection } from "@/ui/paths";
import { fill } from "@/ui/format/template";
import type { LockText } from "@/ui/hooks/useLockText";

/** 每个设置分区看真实数据要的权限（页面的演示 / 真实判断与横幅共用这一份） */
export const SECTION_PERMISSION: Record<SettingsSection, Permission> = {
  notify: "notify.manage",
  ai: "ai.settings.read",
  members: "user.manage",
  clusters: "clusters.manage",
  github: "github.manage",
  audit: "audit.read",
  about: "audit.read",
};

export function demoBannerParts(lock: LockText, s: { demoBanner: string }): { text: string; showLogin: boolean } {
  return { text: fill(s.demoBanner, { need: lock.title, hint: lock.hint }), showLogin: !lock.loggedIn };
}
