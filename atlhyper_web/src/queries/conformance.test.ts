import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({
  getServiceConformance: vi.fn(),
  getConformanceList: vi.fn(),
  recheckServiceConformance: vi.fn(),
}));
vi.mock("@/api/conformance", () => api);

import { recheckConformanceMutation, serviceConformanceQuery } from "./conformance";

describe("recheckConformanceMutation", () => {
  it("重查的结果放进这个服务的体检卡（与卡同一个键，带环境），不让卡立刻重取", async () => {
    const view = { status: "ok", checkedAt: "2026-12-01T03:00:00Z" };
    api.recheckServiceConformance.mockResolvedValue(view);
    const client = new QueryClient();
    const key = serviceConformanceQuery("cluster-a", "shop", "gateway", "dev").queryKey;
    client.setQueryData(key, { status: "ok", checkedAt: "2026-12-01T02:50:00Z" } as never);
    const opts = recheckConformanceMutation();
    const target = { clusterId: "cluster-a", namespace: "shop", name: "gateway", env: "dev" };
    const result = await opts.mutationFn!(target, { client, meta: undefined } as never);
    await opts.onSuccess!(result, target, undefined, { client, meta: undefined } as never);
    expect(api.recheckServiceConformance).toHaveBeenCalledWith("cluster-a", "shop", "gateway", "dev");
    expect(client.getQueryData(key)).toEqual(view);
    expect(client.getQueryState(key)?.isInvalidated).toBe(false);
  });
});
