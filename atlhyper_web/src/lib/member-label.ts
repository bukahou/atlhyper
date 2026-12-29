/**
 * 成员名单上这一行写的名字（纯函数）。
 */
import type { MemberListItem } from "@/types/auth";

/**
 * 怎么称呼由后端给（没有名字的写邮箱，再没有才是编号）；titledByEmail 时写的就是邮箱，下面不用再写一遍。
 * 用外部账号登录的，后端给的名字后面带着「 (google)」，名单上旁边一列就是登录方式，这里去掉
 */
export function memberLabel(m: Pick<MemberListItem, "name" | "email" | "upstream">): { name: string; titledByEmail: boolean } {
  const suffix = ` (${m.upstream})`;
  const name = m.upstream && m.name.endsWith(suffix) ? m.name.slice(0, -suffix.length) : m.name;
  return { name, titledByEmail: m.email !== "" && name === m.email };
}
