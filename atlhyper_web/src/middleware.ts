import { NextRequest, NextResponse } from "next/server";

/**
 * API 代理中间件
 * 将 /api/v2/* 等请求代理到后端 Controller
 * API_URL 环境变量在运行时读取（类似 Kibana）
 *
 * ⚠️ 代理在【这里】，不在 next.config.ts —— 那里没有 rewrites 段。
 *    src/config/env.ts 的注释曾指错文件，两处现已互相指向，避免再找错地方。
 */
export function middleware(request: NextRequest) {
  // 只在下面 config.matcher 列的前缀上运行（前缀只写在那一处）
  const { pathname } = request.nextUrl;

  // 从环境变量读取后端地址（运行时）
  const apiUrl = process.env.API_URL || "http://localhost:8080";

  // 构建目标 URL
  const targetUrl = new URL(pathname + request.nextUrl.search, apiUrl);

  // 复制请求头
  const headers = new Headers(request.headers);
  // 移除 host 头，让目标服务器使用自己的 host
  headers.delete("host");

  // 代理请求
  return NextResponse.rewrite(targetUrl, {
    request: {
      headers,
    },
  });
}

// 代理到后端的前缀：网关的路由都在这两个前缀下（Next 要求 matcher 是字面值，不能从变量算出来）
export const config = {
  matcher: ["/api/v2/:path*", "/api/github/:path*"],
};
