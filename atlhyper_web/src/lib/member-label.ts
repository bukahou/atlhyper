/**
 * 成员名单上这一行写的名字（纯函数）。
 */
import type { MemberListItem } from "@/types/auth";

/**
 * 没填名字、也没有账号名的写邮箱（只有管得了成员的人看得到名单），再没有才是编号；titledByEmail 时下面不用再写一遍邮箱。
 * 用外部账号登录的，后端给的名字后面带着「 (google)」，名单上旁边一列就是登录方式，这里去掉
 */
export function memberLabel(m: Pick<MemberListItem, "name" | "username" | "displayName" | "email" | "upstream">): { name: string; titledByEmail: boolean } {
  if (!m.displayName && !m.username && m.email) return { name: m.email, titledByEmail: true };
  const suffix = ` (${m.upstream})`;
  return { name: m.upstream && m.name.endsWith(suffix) ? m.name.slice(0, -suffix.length) : m.name, titledByEmail: false };
}
