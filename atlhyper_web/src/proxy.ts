/**
 * 设计规范页（/kit）只在开发时与浏览器测试里打得开（后者带 KIT_PAGE=on），正式环境回 404。
 * 判断放在这里：页面都是到了浏览器才画内容的，页面里再说「没有」时状态码已经是 200 了
 */
import { NextResponse, type NextRequest } from "next/server";

export function proxy(request: NextRequest): NextResponse {
  if (process.env.NODE_ENV !== "production" || process.env.KIT_PAGE === "on") return NextResponse.next();
  return NextResponse.rewrite(new URL("/_not-found", request.url), { status: 404 });
}

export const config = { matcher: "/kit" };
