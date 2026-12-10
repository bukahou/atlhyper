import { describe, expect, it, vi } from "vitest";

// api 层返回 axios 形状（{ data: { data } }）
const observeApi = vi.hoisted(() => ({ getLogsHistogram: vi.fn() }));
vi.mock("@/api/observe-logs", () => observeApi);

import { queryLogHistogram } from "./logs-fetch";

describe("queryLogHistogram", () => {
  it("左侧的服务、命名空间分布随柱图那份一起交给页面", async () => {
    const services = [{ service: "api", count: 9 }];
    const namespaces = [{ namespace: "shop", count: 9 }];
    observeApi.getLogsHistogram.mockResolvedValueOnce({ data: { data: { buckets: [], intervalMs: 1000, points: [], total: 9, levels: { error: 0, warn: 0, info: 9, other: 0 }, services, namespaces } } });
    const got = await queryLogHistogram("c1", { since: "7d" });
    expect(got.services).toEqual(services);
    expect(got.namespaces).toEqual(namespaces);
  });
});
