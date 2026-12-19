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

const nextConfig: NextConfig = {
  output: "standalone",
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
  // API 代理通过 middleware.ts 实现（运行时读取 API_URL 环境变量）
  experimental: {
    // 代理到后端的请求在这么久没有数据时断开（默认 30 秒）。经指令通道的查询最多等 Agent 30 秒，
    // 后端普通接口的写超时是 60 秒；AI 对话的流每 15 秒有心跳，不受它影响
    proxyTimeout: 120_000,
  },
};

export default nextConfig;
