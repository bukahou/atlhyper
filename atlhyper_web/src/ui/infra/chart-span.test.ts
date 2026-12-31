import { describe, expect, it } from "vitest";
import { chartSpan, rangeHours } from "./chart-span";

describe("节点与机器页的图看哪一段", () => {
  const past = { kind: "custom", from: "2030-01-01T00:00:00Z", to: "2030-01-01T00:20:00Z" } as const;

  it("固定的几档是最近几小时，写明起止的照起止", () => {
    expect([chartSpan({ kind: "preset", preset: "24h" }), chartSpan({ kind: "preset", preset: "15m" }), chartSpan(past)]).toEqual([{ hours: 24 }, { hours: 1 }, { start: past.from, end: past.to }]);
  });

  it("只收小时数的接口：按跨度取整，最多 7 天", () => {
    expect([rangeHours(past), rangeHours({ ...past, to: "2030-01-01T02:10:00Z" }), rangeHours({ ...past, to: "2030-02-01T00:00:00Z" })]).toEqual([1, 3, 168]);
  });
});
