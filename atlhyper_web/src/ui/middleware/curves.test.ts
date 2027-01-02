import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import type { MiddlewareHistory } from "@/api/middleware";
import { curveCharts } from "./curves";

type Curve = MiddlewareHistory["curves"][number];
const curve = (pod: string, role: string, key: string, values: number[], quiet = false): Curve => ({ pod, role, key, quiet, points: values.map((value, i) => ({ timestamp: `2026-12-01T00:0${i}:00Z`, value })) });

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
    const { charts, quiet } = curveCharts([curve("a", "redis", "evicted", [0, 0], true), curve("a", "redis", "connections", [0, 0]), curve("a", "redis", "hitPct", [90])]);
    expect(charts.map((c) => c.key)).toEqual(["connections"]);
    expect(quiet).toEqual(["evicted"]);
  });
  it("主控给的各种样子：画哪几张（带角色的写在后面）、哪几样收成一句", () => {
    const recorded = JSON.parse(readFileSync(path.resolve(__dirname, "../../../../atlhyper_master/shared/model/testdata/middleware_curves.json"), "utf8")) as Record<string, Curve[]>;
    const shown = Object.entries(recorded).map(([name, curves]) => {
      const { charts, quiet } = curveCharts(curves);
      return [name, charts.map((c) => [c.key, c.role, ...c.curves.map((x) => x.pod)].filter(Boolean).join(" ")), quiet];
    });
    expect(shown).toEqual([
      ["几个实例都没有失败", ["storage", "memory tidb sql-0", "memory tikv kv-0"], ["failedPct"]],
      ["有一个实例失败过", ["failedPct sql-0 sql-1"], []],
      ["一种角色有失败、另一种没有", ["failedPct tidb sql-0"], ["failedPct"]],
      ["没有淘汰；连接、命令是 0 照画", ["connections cache-0", "commands cache-0"], ["evicted"]],
      ["只有一个点的画不出来，不算数", [], ["evicted"]],
      ["都只有一个点", [], []],
    ]);
  });
});
