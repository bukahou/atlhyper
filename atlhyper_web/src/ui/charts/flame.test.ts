import { describe, expect, it } from "vitest";
import { clipLabel, flameRows, type FlameNode } from "./flame";

const node = (name: string, value: number, children: FlameNode[] = [], cls: FlameNode["class"] = "lib"): FlameNode => ({ name, value, class: cls, children });

describe("flameRows", () => {
  it("宽度按占根的比例，子节点从父节点左边开始依次排", () => {
    const { rows, depth } = flameRows(node("all", 100, [node("a", 60, [node("a1", 30)]), node("b", 40)]), 1000);
    expect(depth).toBe(3);
    expect(rows.map((r) => [r.node.name, r.x, r.w, r.depth])).toEqual([
      ["all", 0, 1000, 0],
      ["a", 0, 600, 1],
      ["a1", 0, 300, 2],
      ["b", 600, 400, 1],
    ]);
  });
  it("空的剖析没有行", () => {
    expect(flameRows(node("all", 0), 1000).rows).toEqual([]);
  });
});

describe("clipLabel", () => {
  it("放得下原样，放不下截断，太窄不写", () => {
    expect(clipLabel("main.run", 100)).toBe("main.run");
    expect(clipLabel("shop/httpapi.(*Handler).PostCheckout", 66)).toBe("shop/http…");
    expect(clipLabel("abc", 10)).toBe("");
  });
});
