import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升
const datasource = vi.hoisted(() => ({
  queryLogs: vi.fn(),
  queryLogHistogram: vi.fn(),
}));
vi.mock("./logs-fetch", () => datasource);

import type { TimeRangeParams } from "@/lib/time-range";
import { logHistogramQuery, logPagesQuery, traceLogsQuery } from "./observe-logs";
import { REFRESH } from "./refresh";

const filter = { search: "timeout", services: ["gateway"], severities: ["ERROR"], scopes: [] };
const lastHour: TimeRangeParams = { since: "1h" };

beforeEach(() => {
  for (const reader of Object.values(datasource)) reader.mockReset();
});

describe("logHistogramQuery", () => {
  const scope = { ...filter, ...lastHour };

  it("没有集群时不启用；日志计数不需要权限", () => {
    expect(logHistogramQuery("", scope).enabled).toBe(false);
    expect(logHistogramQuery("c1", scope).enabled).toBe(true);
  });

  it("键里带集群、数据源与筛选条件，和列表不是同一份", () => {
    expect(logHistogramQuery("c1", scope).queryKey).toEqual([
      "logs",
      "histogram",
      { clusterId: "c1", ...scope },
    ]);
    expect(logHistogramQuery("c1", scope).queryKey).toEqual(logHistogramQuery("c1", { ...scope }).queryKey);
  });

  it("把取消信号交给数据源", async () => {
    datasource.queryLogHistogram.mockResolvedValue({ buckets: [], intervalMs: 0 });

    await new QueryClient().fetchQuery(logHistogramQuery("c1", scope));

    const [clusterId, params, signal] = datasource.queryLogHistogram.mock.calls[0];
    expect(clusterId).toBe("c1");
    expect(params).toEqual(scope);
    expect(signal).toBeInstanceOf(AbortSignal);
  });
});

describe("traceLogsQuery", () => {
  it("没有集群、没有 traceId 或没有 logs.read 时不启用", () => {
    expect(traceLogsQuery("", "t1", 100, true).enabled).toBe(false);
    expect(traceLogsQuery("c1", "", 100, true).enabled).toBe(false);
    expect(traceLogsQuery("c1", "t1", 100, false).enabled).toBe(false);
    expect(traceLogsQuery("c1", "t1", 100, true).enabled).toBe(true);
  });

  it("按 traceId 取整条链路的日志，把取消信号交给数据源", async () => {
    datasource.queryLogs.mockResolvedValue({ logs: [{ body: "boom" }], total: 1, facets: {} });

    const logs = await new QueryClient().fetchQuery(traceLogsQuery("c1", "t1", 30, true));

    expect(logs).toEqual([{ body: "boom" }]);
    const [clusterId, params, signal] = datasource.queryLogs.mock.calls[0];
    expect(clusterId).toBe("c1");
    expect(params).toEqual({ traceId: "t1", limit: 30 });
    expect(signal).toBeInstanceOf(AbortSignal);
  });

  it("键里带 traceId：切换链路时各用各的缓存", () => {
    expect(traceLogsQuery("c1", "t1", 100, true).queryKey).not.toEqual(traceLogsQuery("c1", "t2", 100, true).queryKey);
  });
});


describe("logPagesQuery", () => {
  const page = (nextOffset: number | null) => ({ logs: [], total: 3000, facets: { services: [], severities: [], scopes: [] }, window: { from: "a", to: "b" }, nextOffset, maxRows: 2000 });
  it("往前翻按后端给的 nextOffset；没有（到头或到上限）就停", () => {
    const q = logPagesQuery("c1", { ...filter, ...lastHour }, true, true);
    expect(q.initialPageParam).toBe(0);
    expect(q.getNextPageParam(page(50), [], 0, [])).toBe(50);
    expect(q.getNextPageParam(page(null), [], 1950, [])).toBeUndefined();
  });
  it("实时的才轮询；暂停（时间窗固定）时不刷新", () => {
    expect(logPagesQuery("c1", { ...filter, ...lastHour }, true, true).refetchInterval).toBe(REFRESH.moderate);
    expect(logPagesQuery("c1", { ...filter, startTime: "a", endTime: "b" }, false, true).refetchInterval).toBe(false);
  });
  it("要 logs.read", () => {
    expect(logPagesQuery("c1", { ...filter, ...lastHour }, true, false).enabled).toBe(false);
  });
  it("把查询条件、这一页的 offset 与取消信号交给数据源", async () => {
    datasource.queryLogs.mockResolvedValue(page(100));
    const client = new QueryClient();
    await client.fetchInfiniteQuery({ ...logPagesQuery("c1", { ...filter, startTime: "a", endTime: "b", limit: 50 }, false, true), pages: 2 });
    expect(datasource.queryLogs).toHaveBeenNthCalledWith(1, "c1", { ...filter, startTime: "a", endTime: "b", limit: 50, offset: 0 }, expect.any(AbortSignal));
    expect(datasource.queryLogs).toHaveBeenNthCalledWith(2, "c1", { ...filter, startTime: "a", endTime: "b", limit: 50, offset: 100 }, expect.any(AbortSignal));
  });
});
