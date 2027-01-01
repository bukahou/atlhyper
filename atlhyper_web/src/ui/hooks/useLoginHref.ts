"use client";

/**
 * 去登录页的地址，登录后回到现在这一页。
 * 只带路径不带查询串：useSearchParams 在外壳里会要求整页包 Suspense，回到同一页已经够用。
 */
import { usePathname } from "next/navigation";
import { paths } from "@/lib/paths";

export function useLoginHref(): string {
  return paths.login(usePathname());
}
