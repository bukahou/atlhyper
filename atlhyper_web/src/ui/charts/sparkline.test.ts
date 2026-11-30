import { describe, expect, it } from "vitest";
import { sparkGeometry } from "./sparkline";

describe("sparkGeometry", () => {
  it("少于两个有效点不画", () => {
    expect(sparkGeometry([])).toBeNull();
    expect(sparkGeometry([3])).toBeNull();
    expect(sparkGeometry([3, Number.NaN])).toBeNull();
  });

  it("从左到右铺满宽度，高的值在上（y 小）", () => {
    const g = sparkGeometry([0, 10], 100, 20)!;
    expect(g.line.startsWith("M0.0,")).toBe(true);
    expect(g.end.x).toBe(100);
    const startY = Number(g.line.split(",")[1].split("L")[0]);
    expect(g.end.y).toBeLessThan(startY);
    expect(g.area.endsWith("L100,20L0,20Z")).toBe(true);
  });

  it("平的线画在中间，不贴边", () => {
    const g = sparkGeometry([5, 5, 5], 100, 20)!;
    expect(g.end.y).toBeCloseTo(10, 0);
  });
});
