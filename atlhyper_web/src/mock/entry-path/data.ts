/**
 * 设置 → 集群 → 入口路径的演示数据（没有 clusters.manage 权限时整页展示，均为虚构）
 *
 * 覆盖页面上的几种情形：推得出背后工作负载的网关、推不出的网关（Service 没有选择器）、原生 Ingress、声明了一项。
 */
import type { EntryPathView } from "@/api/entry-path";

export const MOCK_ENTRY_PATH: EntryPathView = {
  clusterId: "demo-prod",
  derived: {
    hasSnapshot: true,
    gatewaysNotCollected: false,
    gateways: [
      {
        namespace: "edge",
        name: "inner",
        className: "class-b",
        routes: ["shop/api"],
        hosts: ["api.example.com"],
        workload: { namespace: "edge", kind: "Deployment", name: "inner-proxy" },
        workloadUnknown: "",
      },
      { namespace: "gw", name: "main", className: "class-a", routes: ["shop/web"], hosts: ["shop.example.com"], workload: null, workloadUnknown: "no_selector" },
    ],
    ingresses: [{ namespace: "legacy", name: "site", className: "nginx", hosts: ["legacy.example.com"] }],
  },
  declared: [
    { id: 1, namespace: "edge", kind: "Deployment", name: "tunnel", note: "Public traffic enters here first", createdBy: "admin", createdAt: "2026-12-01T00:00:00Z" },
  ],
  candidates: [{ namespace: "kube-system", kind: "DaemonSet", name: "proxy" }],
  options: { kinds: ["Deployment", "DaemonSet", "StatefulSet"], maxItems: 20, noteMaxLength: 200 },
};
