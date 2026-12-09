import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ getPodSeries: vi.fn(), getWorkloadSeries: vi.fn() }));
vi.mock("@/api/pod-series", () => api);

import { podSeriesQuery } from "./pod-series";
import { REFRESH } from "./refresh";

const range = { key: "1h", resolve: () => ({ from: "2026-12-09T07:00:00Z", to: "2026-12-09T08:00:00Z" }) };

beforeEach(() => {
  api.getPodSeries.mockReset();
});

describe("podSeriesQuery（一个 Pod 的曲线）", () => {
  it("键里带集群、命名空间、Pod、指标与时间范围的描述（不带每次都变的起止）", () => {
    expect(podSeriesQuery("c1", "shop", "web-1", "memory", range).queryKey).toEqual([
      "pod-series",
      "pod",
      { clusterId: "c1", namespace: "shop", name: "web-1", metric: "memory", range: "1h" },
    ]);
  });

  it("缺集群、命名空间或名字时不取", () => {
    expect(podSeriesQuery("", "shop", "web-1", "cpu", range).enabled).toBe(false);
    expect(podSeriesQuery("c1", "", "web-1", "cpu", range).enabled).toBe(false);
    expect(podSeriesQuery("c1", "shop", "", "cpu", range).enabled).toBe(false);
    expect(podSeriesQuery("c1", "shop", "web-1", "cpu", range).enabled).toBe(true);
  });

  it("取数时按那一刻的起止调接口，带上取消信号；按「慢」的一档刷新", async () => {
    const view = { points: [] };
    api.getPodSeries.mockResolvedValue(view);
    const got = await new QueryClient().fetchQuery(podSeriesQuery("c1", "shop", "web-1", "cpu", range));
    expect(got).toBe(view);
    const [clusterId, namespace, name, metric, window, signal] = api.getPodSeries.mock.calls[0];
    expect([clusterId, namespace, name, metric, window]).toEqual(["c1", "shop", "web-1", "cpu", { from: "2026-12-09T07:00:00Z", to: "2026-12-09T08:00:00Z" }]);
    expect(signal).toBeInstanceOf(AbortSignal);
    expect(podSeriesQuery("c1", "shop", "web-1", "cpu", range).refetchInterval).toBe(REFRESH.slow);
  });
});
