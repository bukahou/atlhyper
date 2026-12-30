import { describe, expect, it } from "vitest";
import { boxLayout, linkPath, linkWidth, TILE, type MapBox } from "./map-layout";

const box = (...columns: number[]): MapBox => ({
  id: "shop@production", title: "shop", outside: false, envGroup: "production", environments: ["prod"], tone: "ok", rps: 1, columns: columns.length, links: [],
  tiles: columns.flatMap((n, column) => Array.from({ length: n }, (_, i) => ({ key: `${column}-${i}`, nodeId: `${column}-${i}`, column, guest: false, rps: 1 }))),
});

const overlapping = (b: MapBox, room: number) => {
  const l = boxLayout(b, room);
  const at = Object.values(l.at);
  return at.some((p, i) => at.some((q, j) => i < j && Math.abs(p.x - q.x) < l.tileWidth && Math.abs(p.y - q.y) < l.tileHeight));
};

describe("boxLayout", () => {
  it("每一块都在框里、互不盖住：平常的、二十多个挤在一列的、手机宽度的", () => {
    for (const [b, room] of [[box(1, 1, 4, 2), 1100], [box(1, 1, 24, 2), 1100], [box(1, 2, 5, 3), 360]] as const) {
      const l = boxLayout(b, room);
      expect(overlapping(b, room)).toBe(false);
      for (const p of Object.values(l.at)) {
        expect(p.x + l.tileWidth).toBeLessThanOrEqual(l.width);
        expect(p.y + l.tileHeight).toBeLessThanOrEqual(l.height);
      }
    }
  });
  it("块多时换成矮的；窄屏方块不缩到看不清，框比屏幕宽", () => {
    expect(boxLayout(box(1, 24), 900)).toMatchObject({ compact: true, tileHeight: TILE.compactHeight });
    expect(boxLayout(box(1, 10), 900).compact).toBe(false);
    const phone = boxLayout(box(1, 1, 3, 1), 360);
    expect(phone.tileWidth).toBe(TILE.minWidth);
    expect(phone.width).toBeGreaterThan(360);
  });
  it("块少的列上下居中", () => {
    const l = boxLayout(box(1, 3), 900);
    expect(l.at["0-0"].y).toBe(l.at["1-1"].y);
  });
});

describe("linkPath", () => {
  it("从左边方块的右侧到右边方块的左侧；有一端不在框里时没有线", () => {
    const l = boxLayout(box(1, 1), 900);
    const y = l.at["0-0"].y + l.tileHeight / 2;
    expect(linkPath(l, "0-0", "1-0")?.line.startsWith(`M${l.at["0-0"].x + l.tileWidth} ${y}`)).toBe(true);
    expect(linkPath(l, "0-0", "nope")).toBeNull();
  });
  it("隔着一列的线不从中间的方块底下穿过去（看着会像是它在调）", () => {
    for (const middle of [1, 2, 3, 5]) {
      const l = boxLayout(box(1, middle, 1), 900);
      const line = linkPath(l, "0-0", "2-0")?.line ?? "";
      const [, y] = /C[\d. -]+? ([\d.]+)H/.exec(line) ?? [];
      expect(y, "经过中间那一列").toBeDefined();
      const tops = Array.from({ length: middle }, (_, i) => l.at[`1-${i}`].y);
      expect(tops.some((top) => Number(y) > top && Number(y) < top + l.tileHeight), `中间 ${middle} 块：${line}`).toBe(false);
    }
  });
  it("往回调的也画得出来", () => {
    expect(linkPath(boxLayout(box(1, 1), 900), "1-0", "0-0")?.line).toContain("S");
  });
});

describe("linkWidth", () => {
  it("请求越多越粗，最少也看得见；说不出来的不当成 0", () => {
    expect(linkWidth(100, 100)).toBeGreaterThan(linkWidth(10, 100));
    expect(linkWidth(10, 100)).toBeGreaterThan(linkWidth(0.01, 100));
    expect(linkWidth(0, 100)).toBeGreaterThanOrEqual(1);
    expect(linkWidth(null, 100)).toBeGreaterThan(linkWidth(0, 100));
  });
});
