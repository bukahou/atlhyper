import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升
const datasource = vi.hoisted(() => ({
  getSLODomains: vi.fn(),
  getSLODomainHistory: vi.fn(),
  getSLOLatencyDistribution: vi.fn(),
  upsertSLOTarget: vi.fn(),
}));
vi.mock("./slo-fetch", () => datasource);

import { sloKeys } from "./keys";
import {
  sloDomainHistoryQuery,
  sloDomainsForRangeQuery,
  sloLatencyDistributionQuery,
  upsertSLOTargetMutation,
} from "./observe-slo";
import { REFRESH } from "./refresh";

beforeEach(() => {
  for (const reader of Object.values(datasource)) reader.mockReset();
});

describe("sloDomainsForRangeQuery", () => {
  const lastHour = { since: "1h" };

  it("没有选定集群、还不知道看哪一组环境时不启用", () => {
    expect(sloDomainsForRangeQuery("", lastHour, "").enabled).toBe(false);
    expect(sloDomainsForRangeQuery("c1", lastHour, null).enabled).toBe(false);
    expect(sloDomainsForRangeQuery("c1", lastHour, "").enabled).toBe(true);
  });

  it("键里带集群、时间范围与环境：换一样就是另一份数据", () => {
    const key = (...args: Parameters<typeof sloDomainsForRangeQuery>) => sloDomainsForRangeQuery(...args).queryKey;
    expect(key("c1", lastHour, "production")).toEqual(key("c1", lastHour, "production"));
    for (const other of [key("c2", lastHour, "production"), key("c1", { since: "6h" }, "production"), key("c1", lastHour, "dev")]) expect(other).not.toEqual(key("c1", lastHour, "production"));
  });

  it("把集群、时间范围、环境与取消信号交给数据源；缺了页面要用的字段时报错，不当成没有", async () => {
    const list = { domains: [], summary: {}, probes: {} };
    datasource.getSLODomains.mockResolvedValue(list);
    expect(await new QueryClient().fetchQuery(sloDomainsForRangeQuery("c1", lastHour, "dev"))).toBe(list);
    const [params, signal] = datasource.getSLODomains.mock.calls[0];
    expect(params).toEqual({ clusterId: "c1", since: "1h", envGroup: "dev" });
    expect(signal).toBeInstanceOf(AbortSignal);

    datasource.getSLODomains.mockResolvedValue({ domains: [], summary: {} });
    await expect(new QueryClient().fetchQuery({ ...sloDomainsForRangeQuery("c1", lastHour, ""), retry: false })).rejects.toThrow();
  });

  it("30 秒轮询，保鲜时间等长", () => {
    const options = sloDomainsForRangeQuery("c1", lastHour, "");
    expect(options.refetchInterval).toBe(REFRESH.slow);
    expect(options.staleTime).toBe(REFRESH.slow);
  });
});

describe("sloDomainHistoryQuery / sloLatencyDistributionQuery", () => {
  it("没有集群或域名为空时不启用", () => {
    expect(sloDomainHistoryQuery("", "a.example.com", "1h").enabled).toBe(false);
    expect(sloDomainHistoryQuery("c1", "", "1h").enabled).toBe(false);
    expect(sloDomainHistoryQuery("c1", "a.example.com", "1h").enabled).toBe(true);
    expect(sloLatencyDistributionQuery("", "a.example.com", "1h").enabled).toBe(false);
    expect(sloLatencyDistributionQuery("c1", "", "1h").enabled).toBe(false);
    expect(sloLatencyDistributionQuery("c1", "a.example.com", "1h").enabled).toBe(true);
  });

  it("键里带域名与窗口：换窗口时各用各的缓存", () => {
    expect(sloDomainHistoryQuery("c1", "a.example.com", "1h").queryKey).toEqual([
      "slo",
      "domain-history",
      { clusterId: "c1", host: "a.example.com", window: "1h" },
    ]);
    expect(sloLatencyDistributionQuery("c1", "a.example.com", "24h").queryKey).toEqual([
      "slo",
      "latency",
      { clusterId: "c1", domain: "a.example.com", window: "24h" },
    ]);
  });

  it("把取消信号交给数据源", async () => {
    datasource.getSLODomainHistory.mockResolvedValue({ host: "a.example.com", history: [], windowDays: 7, stepSeconds: 0 });
    datasource.getSLOLatencyDistribution.mockResolvedValue({ domain: "a.example.com", buckets: [] });
    const client = new QueryClient();

    await client.fetchQuery(sloDomainHistoryQuery("c1", "a.example.com", "1h"));
    await client.fetchQuery(sloLatencyDistributionQuery("c1", "a.example.com", "1h"));

    const [historyParams, historySignal] = datasource.getSLODomainHistory.mock.calls[0];
    expect(historyParams).toEqual({ clusterId: "c1", host: "a.example.com", timeRange: "1h" });
    expect(historySignal).toBeInstanceOf(AbortSignal);
    const [latencyParams, latencySignal] = datasource.getSLOLatencyDistribution.mock.calls[0];
    expect(latencyParams).toEqual({ clusterId: "c1", domain: "a.example.com", timeRange: "1h" });
    expect(latencySignal).toBeInstanceOf(AbortSignal);
  });
});

describe("upsertSLOTargetMutation", () => {
  const target = { host: "a.example.com", windowDays: 7, availabilityTarget: 99.9, p95LatencyTarget: 300 };

  it("保存到当前集群；成功后让全部 SLO 查询重新取数（目标变了，预算与状态都跟着变）", async () => {
    datasource.upsertSLOTarget.mockResolvedValue({ data: { status: "ok" } });
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, "invalidateQueries");

    await client.getMutationCache().build(client, upsertSLOTargetMutation("c1")).execute(target);

    expect(datasource.upsertSLOTarget).toHaveBeenCalledWith({ clusterId: "c1", ...target });
    expect(invalidate).toHaveBeenCalledWith({ queryKey: sloKeys.all });
  });

  it("保存失败时不刷新", async () => {
    datasource.upsertSLOTarget.mockRejectedValue(new Error("forbidden"));
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, "invalidateQueries");

    await expect(
      client.getMutationCache().build(client, upsertSLOTargetMutation("c1")).execute(target),
    ).rejects.toThrow("forbidden");
    expect(invalidate).not.toHaveBeenCalled();
  });
});
