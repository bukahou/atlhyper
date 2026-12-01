import { describe, expect, it } from "vitest";
import { mapEdgePath, mapLayout } from "./map-layout";

describe("mapLayout", () => {
  const nodes = [
    { id: "e1", tier: "entry" },
    { id: "g", tier: "edge" },
    { id: "a1", tier: "app" },
    { id: "a2", tier: "app" },
    { id: "db", tier: "data" },
    { id: "x", tier: "weird" },
  ];
  it("每层一列，层里从上往下排；不认识的层不画", () => {
    const l = mapLayout(nodes);
    expect(l.pos.e1.x).toBeLessThan(l.pos.g.x);
    expect(l.pos.a1.x).toBe(l.pos.a2.x);
    expect(l.pos.a2.y).toBeGreaterThan(l.pos.a1.y);
    expect(l.pos.db.x).toBeGreaterThan(l.pos.a1.x);
    expect(l.pos.x).toBeUndefined();
    expect(l.height).toBeGreaterThan(l.pos.a2.y);
  });
  it("线从左边方块的右侧连到右边方块的左侧；一端不在图上不画", () => {
    const l = mapLayout(nodes);
    expect(mapEdgePath(l, "g", "a1")).toMatch(/^M500,.* 580,/);
    expect(mapEdgePath(l, "g", "nope")).toBeNull();
  });
});
