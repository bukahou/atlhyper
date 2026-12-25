import type { NextConfig } from "next";

// 旧界面的地址 → 新界面的对应页（书签与已经发出去的通知里还有这些地址）。
// 旧通知里的事件链接是 /aiops/incidents?incident=<编号>，要先于不带参数的那条匹配
const legacyClusterKinds: Record<string, string> = {
  pod: "pod", deployment: "deployment", statefulset: "statefulset", daemonset: "daemonset", job: "job", cronjob: "cronjob",
  service: "service", ingress: "ingress", netpol: "networkpolicy", pv: "persistentvolume", pvc: "persistentvolumeclaim",
  sa: "serviceaccount", namespace: "namespace", quota: "resourcequota", limit: "limitrange", event: "event",
};
const legacyRedirects = [
  { source: "/aiops/incidents", has: [{ type: "query" as const, key: "incident", value: "(?<id>.+)" }], destination: "/incidents/:id", permanent: true },
  { source: "/aiops/incidents", destination: "/incidents", permanent: true },
  { source: "/overview", destination: "/", permanent: true },
  { source: "/aiops/chat", destination: "/ask", permanent: true },
  { source: "/aiops/topology", destination: "/services/map", permanent: true },
  { source: "/aiops/risk", destination: "/services", permanent: true },
  { source: "/observe/apm", destination: "/services", permanent: true },
  { source: "/observe/logs", destination: "/logs", permanent: true },
  { source: "/observe/metrics", destination: "/infra", permanent: true },
  { source: "/observe/slo", destination: "/slo", permanent: true },
  { source: "/cluster/node", destination: "/infra", permanent: true },
  ...Object.entries(legacyClusterKinds).map(([old, kind]) => ({ source: `/cluster/${old}`, destination: `/infra/resources/${kind}`, permanent: true })),
  { source: "/admin/audit", destination: "/settings/audit", permanent: true },
  { source: "/admin/commands", destination: "/settings/audit", permanent: true },
  { source: "/admin/clusters", destination: "/settings/clusters", permanent: true },
  { source: "/admin/users", destination: "/settings/members", permanent: true },
  { source: "/admin/roles", destination: "/settings/members", permanent: true },
  { source: "/admin/service-accounts", destination: "/settings/members", permanent: true },
  { source: "/settings/notif", destination: "/settings/notify", permanent: true },
  { source: "/about", destination: "/settings/about", permanent: true },
  // 设置 · GitHub 改名为设置 · 代码来源（以服务为主视图，GitHub 连接与仓库在「GitHub」页签）
  { source: "/settings/github", destination: "/settings/code?tab=github", permanent: true },
];

/**
 * 每个响应（页面、静态文件、转给后端的接口）都带：
 * 不许别的站把页面嵌进去、不许插件内容、<base> 只能指本站、图片只加载本站的、脚本只向本站发请求、内容按声明的类型解、离开本站时不带来源地址；
 * 用过 HTTPS 之后半年内只走 HTTPS（只管本域名，不管子域名；浏览器不理会 HTTP 响应里的这一条）。
 * 脚本来源没有限制：页面里有 Next 写的内联脚本，要先给它们加一次性标记
 */
const securityHeaders = [
  { key: "Content-Security-Policy", value: "frame-ancestors 'none'; object-src 'none'; base-uri 'self'; img-src 'self' data: blob:; connect-src 'self'" },
  { key: "X-Frame-Options", value: "DENY" },
  { key: "X-Content-Type-Options", value: "nosniff" },
  { key: "Referrer-Policy", value: "same-origin" },
  { key: "Strict-Transport-Security", value: "max-age=15552000" },
];

const nextConfig: NextConfig = {
  output: "standalone",
  poweredByHeader: false,
  images: {
    unoptimized: true,
  },
  // 新界面曾在 /next 下：旧书签与旧链接跳到去掉 /next 的同一路径（查询串原样带上）
  async redirects() {
    return [
      { source: "/next", destination: "/", permanent: true },
      { source: "/next/:path*", destination: "/:path*", permanent: true },
      ...legacyRedirects,
    ];
  },
  async headers() {
    return [{ source: "/:path*", headers: securityHeaders }];
  },
};

export default nextConfig;
