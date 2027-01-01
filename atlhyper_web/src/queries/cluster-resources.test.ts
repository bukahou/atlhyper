import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升。
const request = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("@/api/request", () => request);

import type { ListedResourceKind } from "@/api/resource-lists";
import { resourceListQuery } from "./cluster-lists";
import { REFRESH } from "./refresh";

beforeEach(() => request.get.mockReset());

// 写成 Record：登记了新的一类而这里没写地址时，类型检查不过
const PATHS: Record<ListedResourceKind, string> = {
  deployment: "/api/v2/deployments",
  statefulset: "/api/v2/statefulsets",
  daemonset: "/api/v2/daemonsets",
  job: "/api/v2/jobs",
  cronjob: "/api/v2/cronjobs",
  hpa: "/api/v2/hpas",
  pod: "/api/v2/pods",
  service: "/api/v2/services",
  ingress: "/api/v2/ingresses",
  gateway: "/api/v2/gateways",
  httproute: "/api/v2/httproutes",
  netpol: "/api/v2/network-policies",
  pv: "/api/v2/pvs",
  pvc: "/api/v2/pvcs",
  sa: "/api/v2/service-accounts",
  quota: "/api/v2/resource-quotas",
  limit: "/api/v2/limit-ranges",
};

describe.each(Object.entries(PATHS) as [ListedResourceKind, string][])("%s 列表", (kind, path) => {
  it("没有选定集群时不启用", () => {
    expect(resourceListQuery(kind, "").enabled).toBe(false);
    expect(resourceListQuery(kind, "c1").enabled).toBe(true);
  });

  it("键里带 clusterId", () => {
    expect(resourceListQuery(kind, "c1").queryKey).toEqual(["cluster", `${kind}-list`, { clusterId: "c1" }]);
  });

  it("按集群向这一类的地址取数，把取消信号交下去，返回各行与采集情况", async () => {
    const collection = { state: "collected", lastSuccessAt: null, reason: null };
    request.get.mockResolvedValue({ data: { message: "ok", data: [{ name: "a" }], total: 1, collection } });

    const result = await new QueryClient().fetchQuery(resourceListQuery(kind, "c1"));

    expect(result).toEqual({ items: [{ name: "a" }], collection });
    expect(request.get).toHaveBeenCalledTimes(1);
    const [calledPath, params, signal] = request.get.mock.calls[0];
    expect(calledPath).toBe(path);
    expect(params).toEqual({ cluster_id: "c1" });
    expect(signal).toBeInstanceOf(AbortSignal);
  });

  it("按默认档轮询", () => {
    const query = resourceListQuery(kind, "c1");
    expect(query.refetchInterval).toBe(REFRESH.standard);
    expect(query.staleTime).toBe(REFRESH.standard);
  });
});
