import type { NextConfig } from "next";
import { PHASE_DEVELOPMENT_SERVER } from "next/constants";

/** 开发时本机主控的地址：端口与主控读同一个变量 */
const DEV_MASTER = `http://localhost:${process.env.MASTER_GATEWAY_PORT || "8080"}`;

/** next dev：页面由 Next 给、改了马上看得到，接口转给本机的主控。不压缩：压缩会把流式回答攒到最后才发出去 */
const development: NextConfig = {
  compress: false,
  rewrites: async () => [{ source: "/api/:path*", destination: `${DEV_MASTER}/api/:path*` }],
};

/**
 * next build：页面导成静态文件（out/），由 scripts/pack-pages.mjs 放进主控，主控自己给。
 * 响应头、旧地址跳转、找不到的地址回什么都在主控那一侧（atlhyper_master/api/webui）。
 */
const exported: NextConfig = {
  output: "export",
  // 与镜像标签同一个：两种架构的镜像各构建一次，页面认的是同一版
  generateBuildId: async () => process.env.NEXT_PUBLIC_APP_VERSION || null,
};

export default function nextConfig(phase: string): NextConfig {
  return phase === PHASE_DEVELOPMENT_SERVER ? development : exported;
}
