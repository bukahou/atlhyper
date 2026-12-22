import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升
const datasource = vi.hoisted(() => ({
  getAPMServices: vi.fn(),
  getTopology: vi.fn(),
  getOperations: vi.fn(),
  queryTraces: vi.fn(),
  getTraceDetail: vi.fn(),
  getServiceTimeSeries: vi.fn(),
  getHTTPStats: vi.fn(),
  getDBStats: vi.fn(),
  getCorrelations: vi.fn(),
}));
vi.mock("./apm-fetch", () => datasource);

import type { TimeRangeParams } from "@/lib/time-range";
import { apmCorrelationsQuery, apmServiceSeriesQuery, apmTraceDetailQuery, apmTracesQuery } from "./observe-apm";

const lastHour: TimeRangeParams = { since: "1h" };

beforeEach(() => {
  for (const reader of Object.values(datasource)) reader.mockReset();
});

describe("apmTracesQuery", () => {
  const filter = { service: "gateway", limit: 200 };

  it("链路列表需要 traces.read：没有集群或没有权限时不启用", () => {
    expect(apmTracesQuery("", filter, lastHour, true).enabled).toBe(false);
    expect(apmTracesQuery("c1", filter, lastHour, false).enabled).toBe(false);
    expect(apmTracesQuery("c1", filter, lastHour, true).enabled).toBe(true);
  });

  it("键里带筛选条件：按状态码筛出的链路与全部链路各是一份", () => {
    expect(apmTracesQuery("c1", filter, lastHour, true).queryKey).toEqual([
      "apm",
      "traces",
      { clusterId: "c1", service: "gateway", limit: 200, since: "1h" },
    ]);
    expect(apmTracesQuery("c1", filter, lastHour, true).queryKey).not.toEqual(
      apmTracesQuery("c1", { ...filter, statusCode: "500", method: "GET" }, lastHour, true).queryKey,
    );
  });

  it("把筛选条件、时间范围与取消信号交给数据源", async () => {
    datasource.queryTraces.mockResolvedValue({ traces: [], total: 0 });

    await new QueryClient().fetchQuery(apmTracesQuery("c1", filter, lastHour, true));

    const [clusterId, passedFilter, range, signal] = datasource.queryTraces.mock.calls[0];
    expect([clusterId, passedFilter, range]).toEqual(["c1", filter, { since: "1h" }]);
    expect(signal).toBeInstanceOf(AbortSignal);
  });
});

describe("apmTraceDetailQuery", () => {
  it("没有集群、没有 traceId 或没有 traces.read 时不启用", () => {
    expect(apmTraceDetailQuery("", "t1", true).enabled).toBe(false);
    expect(apmTraceDetailQuery("c1", "", true).enabled).toBe(false);
    expect(apmTraceDetailQuery("c1", "t1", false).enabled).toBe(false);
    expect(apmTraceDetailQuery("c1", "t1", true).enabled).toBe(true);
  });

  it("键里带 traceId：快速切换时显示的一定是最后点的那条", () => {
    expect(apmTraceDetailQuery("c1", "t1", true).queryKey).toEqual([
      "apm",
      "trace-detail",
      { clusterId: "c1", traceId: "t1" },
    ]);
    expect(apmTraceDetailQuery("c1", "t1", true).queryKey).not.toEqual(apmTraceDetailQuery("c1", "t2", true).queryKey);
  });

  it("按 traceId 取详情，把取消信号交给数据源", async () => {
    const detail = { traceId: "t1", spans: [] };
    datasource.getTraceDetail.mockResolvedValue(detail);

    expect(await new QueryClient().fetchQuery(apmTraceDetailQuery("c1", "t1", true))).toBe(detail);

    const [clusterId, traceId, signal] = datasource.getTraceDetail.mock.calls[0];
    expect([clusterId, traceId]).toEqual(["c1", "t1"]);
    expect(signal).toBeInstanceOf(AbortSignal);
  });

  it("链路是历史数据：取到后不自动重取", () => {
    const options = apmTraceDetailQuery("c1", "t1", true);
    expect(options.refetchInterval).toBeUndefined();
    expect(options.staleTime).toBe(Infinity);
  });
});

describe("服务详情：趋势 / HTTP 状态码 / 数据库统计", () => {
  const serviceFactories = [
    { name: "service-series", factory: apmServiceSeriesQuery, reader: datasource.getServiceTimeSeries },
  ];

  it.each(serviceFactories)("$name：没有集群或服务名为空时不启用", ({ factory }) => {
    expect(factory("", "gateway", lastHour).enabled).toBe(false);
    expect(factory("c1", "", lastHour).enabled).toBe(false);
    expect(factory("c1", "gateway", lastHour).enabled).toBe(true);
  });

  it.each(serviceFactories)("$name：键里带服务名与时间范围", ({ name, factory }) => {
    expect(factory("c1", "gateway", lastHour).queryKey).toEqual([
      "apm",
      name,
      { clusterId: "c1", serviceName: "gateway", since: "1h" },
    ]);
  });

  it.each(serviceFactories)("$name：把服务名、时间范围、范围（不给 = 空）与取消信号交给数据源", async ({ factory, reader }) => {
    reader.mockResolvedValue([]);

    await new QueryClient().fetchQuery(factory("c1", "gateway", lastHour) as Parameters<QueryClient["fetchQuery"]>[0]);

    const [clusterId, serviceName, range, scope, signal] = reader.mock.calls[0];
    expect([clusterId, serviceName, range, scope]).toEqual(["c1", "gateway", { since: "1h" }, {}]);
    expect(signal).toBeInstanceOf(AbortSignal);
  });
});

describe("apmCorrelationsQuery", () => {
  const subject = { serviceName: "gateway", correlationMode: "failure" as const };

  it("相关性分析读的是链路属性，需要 traces.read", () => {
    expect(apmCorrelationsQuery("", subject, lastHour, true).enabled).toBe(false);
    expect(apmCorrelationsQuery("c1", subject, lastHour, false).enabled).toBe(false);
    expect(apmCorrelationsQuery("c1", subject, lastHour, true).enabled).toBe(true);
  });

  it("键里带分析模式：失败与延迟两种模式各是一份", () => {
    expect(apmCorrelationsQuery("c1", subject, lastHour, true).queryKey).toEqual([
      "apm",
      "correlations",
      { clusterId: "c1", serviceName: "gateway", correlationMode: "failure", operation: "", since: "1h" },
    ]);
    expect(apmCorrelationsQuery("c1", subject, lastHour, true).queryKey).not.toEqual(
      apmCorrelationsQuery("c1", { ...subject, correlationMode: "latency" }, lastHour, true).queryKey,
    );
  });

  it("把分析对象、时间范围与取消信号交给数据源", async () => {
    datasource.getCorrelations.mockResolvedValue(null);

    await new QueryClient().fetchQuery(apmCorrelationsQuery("c1", subject, lastHour, true));

    const [clusterId, passedSubject, range, signal] = datasource.getCorrelations.mock.calls[0];
    expect([clusterId, passedSubject, range]).toEqual(["c1", subject, { since: "1h" }]);
    expect(signal).toBeInstanceOf(AbortSignal);
  });
});
