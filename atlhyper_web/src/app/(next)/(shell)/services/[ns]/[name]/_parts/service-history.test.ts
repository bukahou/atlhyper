import { describe, expect, it } from "vitest";
import { detailRange, serviceHistoryCells, showsHistory } from "./service-history";

describe("服务的历史曲线", () => {
  it("请求按每小时算，带是那天最少到最多的一小时；失败是百分比；耗时的带顶上是最慢的一小时", () => {
    const { requests, error, p95, p50, p99 } = serviceHistoryCells([
      { timestamp: "2030-01-01T00:00:00Z", rps: 0.5, errorCount: 3, requests: 43200, successRate: 0.98, avgMs: 5, p50Ms: 4, p95Ms: 20, p99Ms: 40, hours: 14, requestsPerHour: { fewest: 100, most: 5000 }, slowestHour: { at: "2030-01-01T03:00:00Z", p95Ms: 90, requests: 12 } },
    ]);
    const t = Date.parse("2030-01-01T00:00:00Z");
    expect(requests).toEqual([{ t, v: 1800, lo: 100, hi: 5000, hours: 14 }]);
    expect([error[0].v.toFixed(6), p50[0].v, p99[0].v]).toEqual(["2.000000", 4, 40]);
    expect(p95).toEqual([{ t, v: 20, hi: 90, hours: 14 }]);
  });

  it("没有请求的那一格：请求是 0，失败与耗时没有点（不当成 0）", () => {
    const { requests, error, p95 } = serviceHistoryCells([{ timestamp: "2030-01-01T00:00:00Z", rps: 0, errorCount: 0, requests: 0 }]);
    expect([requests.map((c) => c.v), error, p95]).toEqual([[0], [], []]);
  });
});

describe("服务页什么时候看存着的历史", () => {
  const custom = (days: number) => ({ kind: "custom", from: "2030-01-01T00:00:00Z", to: new Date(Date.parse("2030-01-01T00:00:00Z") + days * 86400_000).toISOString() }) as const;
  it("90 天、1 年：图看存着的，别的几块看 7 天", () => {
    const quarter = { kind: "preset", preset: "90d" } as const;
    expect([detailRange(quarter), showsHistory(quarter, null)]).toEqual([{ kind: "preset", preset: "7d" }, true]);
  });
  it("自己选的一段：详情照这一段取；接口只有后面一截的，图看存着的", () => {
    expect([detailRange(custom(3)), showsHistory(custom(3), null), showsHistory(custom(3), "2030-01-02T00:00:00Z")]).toEqual([custom(3), false, true]);
  });
  it("选了 30 天以上：详情接口收不了这么长，别的几块看 7 天", () => {
    expect([detailRange(custom(30)), detailRange(custom(31)), showsHistory(custom(31), null)]).toEqual([custom(30), { kind: "preset", preset: "7d" }, true]);
  });
});
