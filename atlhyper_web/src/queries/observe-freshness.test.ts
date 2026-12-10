import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升；api 层返回 axios 形状（{ data: { data } }）
const observeApi = vi.hoisted(() => ({ getSignalFreshness: vi.fn() }));
vi.mock("@/api/observe-metrics", () => observeApi);

import { signalFreshnessQuery } from "./observe-freshness";
import { REFRESH } from "./refresh";

beforeEach(() => observeApi.getSignalFreshness.mockReset());

describe("signalFreshnessQuery", () => {
  it("没有选定集群时不启用", () => {
    expect(signalFreshnessQuery("").enabled).toBe(false);
    expect(signalFreshnessQuery("c1").enabled).toBe(true);
  });

  it("键里只有集群（不带旧的模块演示开关）：四个观测页共用同一份", () => {
    expect(signalFreshnessQuery("c1").queryKey).toEqual(["observe", "signal-freshness", { clusterId: "c1" }]);
  });

  it("解包后返回，并把取消信号交给 api 层；后端没给数据时是 null", async () => {
    const freshness = { signals: [], collectorHealthy: true };
    observeApi.getSignalFreshness.mockResolvedValueOnce({ data: { data: freshness } });
    await expect(new QueryClient().fetchQuery(signalFreshnessQuery("c1"))).resolves.toEqual(freshness);
    const [clusterId, signal] = observeApi.getSignalFreshness.mock.calls[0];
    expect(clusterId).toBe("c1");
    expect(signal).toBeInstanceOf(AbortSignal);

    observeApi.getSignalFreshness.mockResolvedValueOnce({ data: {} });
    await expect(new QueryClient().fetchQuery(signalFreshnessQuery("c1"))).resolves.toBeNull();
  });

  it("一分钟轮询一次，保鲜时间等长：一分钟内切换观测页不重复请求", () => {
    const options = signalFreshnessQuery("c1");
    expect(options.refetchInterval).toBe(REFRESH.minute);
    expect(options.staleTime).toBe(REFRESH.minute);
  });
});
