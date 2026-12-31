import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升；api 层返回 axios 形状
const nodeMetrics = vi.hoisted(() => ({ getNodeMetricsHistory: vi.fn() }));
vi.mock("@/api/node-metrics", () => nodeMetrics);

import { nodeMetricsHistoryQuery } from "./observe-metrics";
import { REFRESH } from "./refresh";

beforeEach(() => {
  for (const reader of Object.values(nodeMetrics)) reader.mockReset();
});


describe("nodeMetricsHistoryQuery", () => {
  it("没有集群或节点名为空时不启用", () => {
    expect(nodeMetricsHistoryQuery("", "node-1", { hours: 1 }).enabled).toBe(false);
    expect(nodeMetricsHistoryQuery("c1", "", { hours: 1 }).enabled).toBe(false);
    expect(nodeMetricsHistoryQuery("c1", "node-1", { hours: 1 }).enabled).toBe(true);
  });

  it("每个「节点 + 时间范围」是一份独立的缓存", () => {
    const base = nodeMetricsHistoryQuery("c1", "node-1", { hours: 1 }).queryKey;
    expect(base).toEqual(["metrics", "node-history", { clusterId: "c1", nodeName: "node-1", hours: 1 }]);
    expect(base).not.toEqual(nodeMetricsHistoryQuery("c1", "node-2", { hours: 1 }).queryKey);
    expect(base).not.toEqual(nodeMetricsHistoryQuery("c1", "node-1", { hours: 24 }).queryKey);
    // 同一节点同一范围，两次生成的键相等：集群趋势图与节点展开面板共用一份
    expect(base).toEqual(nodeMetricsHistoryQuery("c1", "node-1", { hours: 1 }).queryKey);
  });

  it("按节点与小时数取数，把取消信号交给 api 层", async () => {
    const history = { cpu: [] };
    nodeMetrics.getNodeMetricsHistory.mockResolvedValue({ data: history });

    // 曲线与「主磁盘的读写取不到」的原因（后端按快照判）一起给
    expect(await new QueryClient().fetchQuery(nodeMetricsHistoryQuery("c1", "node-1", { hours: 6 }))).toEqual({ series: history });

    const [clusterId, nodeName, span, signal] = nodeMetrics.getNodeMetricsHistory.mock.calls[0];
    expect([clusterId, nodeName, span]).toEqual(["c1", "node-1", { hours: 6 }]);
    expect(signal).toBeInstanceOf(AbortSignal);
  });

  it("不跟着快照的 10 秒轮询走：趋势点是分钟级的，一分钟刷新一次", () => {
    const options = nodeMetricsHistoryQuery("c1", "node-1", { hours: 1 });
    expect(options.refetchInterval).toBe(REFRESH.minute);
    expect(options.staleTime).toBe(REFRESH.minute);
  });
});
