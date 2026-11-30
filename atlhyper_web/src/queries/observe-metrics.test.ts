import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升；api 层返回 axios 形状
const observe = vi.hoisted(() => ({
  getMetricsSummary: vi.fn(),
  getMetricsNodes: vi.fn(),
  getMetricsHardware: vi.fn(),
}));
const nodeMetrics = vi.hoisted(() => ({ getNodeMetricsHistory: vi.fn() }));
vi.mock("@/api/observe-metrics", () => observe);
vi.mock("@/api/node-metrics", () => nodeMetrics);

import { hardwareHealthQuery, metricsSnapshotQuery, nodeMetricsHistoryQuery } from "./observe-metrics";
import { REFRESH } from "./refresh";

beforeEach(() => {
  for (const reader of [...Object.values(observe), ...Object.values(nodeMetrics)]) reader.mockReset();
});

describe("metricsSnapshotQuery / hardwareHealthQuery", () => {
  it("没有选定集群时不启用", () => {
    expect(metricsSnapshotQuery("").enabled).toBe(false);
    expect(hardwareHealthQuery("").enabled).toBe(false);
    expect(metricsSnapshotQuery("c1").enabled).toBe(true);
    expect(hardwareHealthQuery("c1").enabled).toBe(true);
  });

  it("键里只有集群（不带旧的模块演示开关），快照与硬件各是一份", () => {
    expect(metricsSnapshotQuery("c1").queryKey).toEqual(["metrics", "snapshot", { clusterId: "c1" }]);
    expect(hardwareHealthQuery("c1").queryKey).toEqual(["metrics", "hardware", { clusterId: "c1" }]);
  });

  it("快照并行取汇总与节点、解包；把取消信号交给 api 层", async () => {
    const summary = { totalNodes: 2 };
    observe.getMetricsSummary.mockResolvedValue({ data: { data: summary } });
    observe.getMetricsNodes.mockResolvedValue({ data: { data: null } });
    observe.getMetricsHardware.mockResolvedValue({ data: { data: { rows: [] } } });
    const client = new QueryClient();

    expect(await client.fetchQuery(metricsSnapshotQuery("c1"))).toEqual({ summary, nodes: [] });
    expect(await client.fetchQuery(hardwareHealthQuery("c1"))).toEqual({ rows: [] });

    for (const reader of [observe.getMetricsSummary, observe.getMetricsNodes, observe.getMetricsHardware]) {
      const [clusterId, signal] = reader.mock.calls[0];
      expect(clusterId).toBe("c1");
      expect(signal).toBeInstanceOf(AbortSignal);
    }
  });

  it("按 10 秒轮询，保鲜时间与轮询间隔等长", () => {
    for (const options of [metricsSnapshotQuery("c1"), hardwareHealthQuery("c1")]) {
      expect(options.refetchInterval).toBe(REFRESH.fast);
      expect(options.staleTime).toBe(REFRESH.fast);
    }
  });
});

describe("nodeMetricsHistoryQuery", () => {
  it("没有集群或节点名为空时不启用", () => {
    expect(nodeMetricsHistoryQuery("", "node-1", 1).enabled).toBe(false);
    expect(nodeMetricsHistoryQuery("c1", "", 1).enabled).toBe(false);
    expect(nodeMetricsHistoryQuery("c1", "node-1", 1).enabled).toBe(true);
  });

  it("每个「节点 + 时间范围」是一份独立的缓存", () => {
    const base = nodeMetricsHistoryQuery("c1", "node-1", 1).queryKey;
    expect(base).toEqual(["metrics", "node-history", { clusterId: "c1", nodeName: "node-1", hours: 1 }]);
    expect(base).not.toEqual(nodeMetricsHistoryQuery("c1", "node-2", 1).queryKey);
    expect(base).not.toEqual(nodeMetricsHistoryQuery("c1", "node-1", 24).queryKey);
    // 同一节点同一范围，两次生成的键相等：集群趋势图与节点展开面板共用一份
    expect(base).toEqual(nodeMetricsHistoryQuery("c1", "node-1", 1).queryKey);
  });

  it("按节点与小时数取数，把取消信号交给 api 层", async () => {
    const history = { cpu: [] };
    nodeMetrics.getNodeMetricsHistory.mockResolvedValue({ data: history });

    expect(await new QueryClient().fetchQuery(nodeMetricsHistoryQuery("c1", "node-1", 6))).toBe(history);

    const [clusterId, nodeName, hours, signal] = nodeMetrics.getNodeMetricsHistory.mock.calls[0];
    expect([clusterId, nodeName, hours]).toEqual(["c1", "node-1", 6]);
    expect(signal).toBeInstanceOf(AbortSignal);
  });

  it("不跟着快照的 10 秒轮询走：趋势点是分钟级的，一分钟刷新一次", () => {
    const options = nodeMetricsHistoryQuery("c1", "node-1", 1);
    expect(options.refetchInterval).toBe(REFRESH.minute);
    expect(options.staleTime).toBe(REFRESH.minute);
  });
});
