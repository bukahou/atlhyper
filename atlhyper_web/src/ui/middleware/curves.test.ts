import { describe, expect, it } from "vitest";
import type { MiddlewareHistory } from "@/api/middleware";
import { curveCharts } from "./curves";

type Curve = MiddlewareHistory["curves"][number];
const curve = (pod: string, role: string, key: string, values: number[]): Curve => ({ pod, role, key, points: values.map((value, i) => ({ timestamp: `2026-12-01T00:0${i}:00Z`, value })) });

describe("curveCharts", () => {
  it("一样一张，几个实例画在一起，先后照后端给的", () => {
    const { charts } = curveCharts([curve("cache-1", "redis", "commands", [1, 2]), curve("cache-1", "redis", "memory", [5, 6]), curve("cache-0", "redis", "memory", [3, 4])]);
    expect(charts.map((c) => `${c.key}${c.role}`)).toEqual(["memory", "commands"]);
    expect(charts[0].curves.map((c) => [c.pod, c.layer.key, c.layer.points[1].v])).toEqual([["cache-1", "pod0", 6], ["cache-0", "pod1", 4]]);
  });
  it("几种角色都有的一种一张，写明是哪一种", () => {
    const { charts } = curveCharts([curve("", "", "storage", [1, 1]), curve("main-tidb-0", "tidb", "memory", [1, 2]), curve("main-tikv-0", "tikv", "memory", [1, 2])]);
    expect(charts.map((c) => `${c.key}/${c.role}`)).toEqual(["storage/", "memory/tidb", "memory/tikv"]);
  });
  it("没有数的不占一格；一直没有失败、没有淘汰的收成一句", () => {
    const { charts, quiet } = curveCharts([curve("a", "redis", "evicted", [0, 0]), curve("a", "redis", "connections", [0, 0]), curve("a", "redis", "hitPct", [90])]);
    expect(charts.map((c) => c.key)).toEqual(["connections"]);
    expect(quiet).toEqual(["evicted"]);
  });
});
