import { describe, expect, it } from "vitest";
import { mapEdgePath, mapLayout, fitMapText, wrapMapText } from "./map-layout";

const ROOM = { width: 1280, height: 400 };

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
    const l = mapLayout(nodes, ROOM);
    expect(l.pos.e1.x).toBeLessThan(l.pos.g.x);
    expect(l.pos.a1.x).toBe(l.pos.a2.x);
    expect(l.pos.a2.y).toBeGreaterThan(l.pos.a1.y);
    expect(l.pos.db.x).toBeGreaterThan(l.pos.a1.x);
    expect(l.pos.x).toBeUndefined();
    expect(l.height).toBeGreaterThan(l.pos.a2.y);
  });
  it("线从左边方块的右侧连到右边方块的左侧；一端不在图上不画", () => {
    const l = mapLayout(nodes, ROOM);
    expect(mapEdgePath(l, "g", "a1")).toMatch(new RegExp(`^M${l.pos.g.x + l.nodeWidth},.* ${l.pos.a1.x},`));
    expect(mapEdgePath(l, "g", "nope")).toBeNull();
  });
});

describe("mapLayout 按容器的大小排", () => {
  const nodes = [...Array.from({ length: 7 }, (_, i) => ({ id: `a${i}`, tier: "app", depth: 1 })), { id: "b", tier: "app", depth: 2 }, { id: "c", tier: "app", depth: 3 }, { id: "db", tier: "data" }];
  it("宽度正好用满，方块之间给线留出地方", () => {
    const l = mapLayout(nodes, { width: 1280, height: 400 });
    expect(l.width).toBeCloseTo(1280 - 4, -1);
    expect(l.pos.b.x - l.pos.a0.x - l.nodeWidth).toBeGreaterThanOrEqual(60);
  });
  it("太窄时方块不再缩小，图比容器宽（左右滚）", () => {
    const l = mapLayout(nodes, { width: 360, height: 400 });
    expect(l.nodeWidth).toBe(150);
    expect(l.width).toBeGreaterThan(360);
    // 要左右滚时从上往下排，前几列上面不空着
    expect(l.pos.b.y).toBe(l.pos.a0.y);
  });
  it("高的屏幕行距放大、有上限；方块少的那一列上下居中", () => {
    const low = mapLayout(nodes, { width: 1280, height: 200 });
    const high = mapLayout(nodes, { width: 1280, height: 600 });
    const step = (l: typeof low) => l.pos.a1.y - l.pos.a0.y;
    expect(step(low)).toBe(58);
    expect(step(high)).toBeGreaterThan(step(low));
    expect(step(mapLayout(nodes, { width: 1280, height: 5000 }))).toBe(88);
    expect(high.pos.b.y).toBe(high.pos.a3.y);
  });
});

describe("mapLayout 的业务层分列", () => {
  it("业务层按 depth 分成几列（往右越靠后），数据层在最后一列；列头只在业务的第一列写", () => {
    const l = mapLayout([
      { id: "g", tier: "edge", depth: 0 },
      { id: "a", tier: "app", depth: 1 },
      { id: "b", tier: "app", depth: 2 },
      { id: "c", tier: "app", depth: 3 },
      { id: "c2", tier: "app", depth: 3 },
      { id: "db", tier: "data", depth: 0 },
    ], ROOM);
    expect(l.pos.a.x).toBeLessThan(l.pos.b.x);
    expect(l.pos.b.x).toBeLessThan(l.pos.c.x);
    expect(l.pos.c.x).toBe(l.pos.c2.x);
    expect(l.pos.c2.y).toBeGreaterThan(l.pos.c.y);
    expect(l.pos.db.x).toBeGreaterThan(l.pos.c.x);
    expect(l.cols.map((c) => c.tier)).toEqual(["entry", "edge", "app", "data"]);
    expect(l.cols.find((c) => c.tier === "app")!.x).toBe(l.pos.a.x);
    expect(l.width).toBeGreaterThan(l.pos.db.x);
  });
  it("没有数据层的方块时不出「数据」列头，也不空出那一列", () => {
    const l = mapLayout([
      { id: "e", tier: "entry", depth: 0 },
      { id: "g", tier: "edge", depth: 0 },
      { id: "a", tier: "app", depth: 1 },
      { id: "c", tier: "app", depth: 3 },
    ], ROOM);
    expect(l.cols.map((c) => c.tier)).toEqual(["entry", "edge", "app"]);
    expect(l.width).toBe(l.pos.c.x + l.nodeWidth + 4);
  });
  it("没给 depth（旧接口）或没有业务服务时照旧四列", () => {
    const l = mapLayout([
      { id: "a", tier: "app" },
      { id: "db", tier: "data" },
    ], ROOM);
    expect(l.pos.db.x).toBeGreaterThan(l.pos.a.x);
    expect(l.cols).toHaveLength(4);
  });
});

describe("方块里的字", () => {
  // 等宽字体：拉丁字符 0.6 个字号宽，汉字、假名一个字号宽
  const widthOf = (text: string, size: number) => [...text].reduce((n, c) => n + (c.charCodeAt(0) < 0x2e80 ? 0.6 : 1) * size, 0);
  it("装得下的照写；长域名截短并以省略号结尾，不伸出方块", () => {
    expect(fitMapText("checkout", 12.5, 160)).toBe("checkout");
    const long = fitMapText("payments-callback-staging.example.com", 12.5, 160);
    expect(long.startsWith("payments-callback")).toBe(true);
    expect(long.endsWith("…")).toBe(true);
    expect(widthOf(long, 12.5)).toBeLessThanOrEqual(160);
  });
  it("汉字按一个字号宽算", () => {
    const text = fitMapText("命名空间很长很长很长很长 · 120/秒 · 340 毫秒", 11, 160);
    expect(text.endsWith("…")).toBe(true);
    expect(widthOf(text, 11)).toBeLessThanOrEqual(160);
  });
  it("只有名字的方块放不下时折成两行，折在点或横线后面", () => {
    expect(wrapMapText("shop.example.com", 12.5, 160)).toEqual(["shop.example.com"]);
    expect(wrapMapText("payments-callback-staging.example.com", 12.5, 160)).toEqual(["payments-callback-", "staging.example.com"]);
    expect(wrapMapText("a".repeat(60), 12.5, 160)).toHaveLength(1);
  });
});
