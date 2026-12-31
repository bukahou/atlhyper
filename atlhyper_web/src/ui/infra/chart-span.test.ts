import { describe, expect, it } from "vitest";
import { historySpanParams } from "@/api/node-metrics";
import { chartSpan, historySpan, rangeHours } from "./chart-span";

describe("节点与机器页的图看哪一段", () => {
  const past = { kind: "custom", from: "2030-01-01T00:00:00Z", to: "2030-01-01T00:20:00Z" } as const;

  it("固定的几档是最近几小时，写明起止的照起止", () => {
    expect([chartSpan({ kind: "preset", preset: "24h" }), chartSpan({ kind: "preset", preset: "15m" }), chartSpan(past)]).toEqual([{ hours: 24 }, { hours: 1 }, { start: past.from, end: past.to }]);
  });

  it("90 天、1 年写成最近多少天（查询键不随现在变），取数那一刻换成起止、两头都给，正好 365 天不多出几毫秒", () => {
    expect([historySpan({ kind: "preset", preset: "90d" }), historySpan({ kind: "preset", preset: "1y" }), historySpan({ kind: "preset", preset: "7d" }), historySpan(past)]).toEqual([{ days: 90 }, { days: 365 }, { hours: 168 }, { start: past.from, end: past.to }]);
    const now = Date.parse("2030-01-01T00:00:00.123Z");
    expect([historySpanParams({ days: 365 }, now), historySpanParams({ hours: 24 }, now)]).toEqual([{ start: "2029-01-01T00:00:00.123Z", end: "2030-01-01T00:00:00.123Z" }, { hours: 24 }]);
  });

  it("只收小时数的接口：按跨度取整，最多 7 天", () => {
    expect([rangeHours(past), rangeHours({ ...past, to: "2030-01-01T02:10:00Z" }), rangeHours({ ...past, to: "2030-02-01T00:00:00Z" })]).toEqual([1, 3, 168]);
  });
});
