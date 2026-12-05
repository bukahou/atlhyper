import { describe, expect, it } from "vitest";
import { budgetLeft, budgetLeftText } from "./budget";

describe("错误预算还剩多少的写法", () => {
  it("用完了（0 或超支给的负数）写「已用完」、不带单位，不写负数", () => {
    expect(budgetLeft(-100, "已用完")).toEqual({ value: "已用完", unit: "" });
    expect(budgetLeft(0, "已用完")).toEqual({ value: "已用完", unit: "" });
    expect(budgetLeftText(-37.5, "已用完")).toBe("已用完");
  });
  it("还有时取整带 %，有但不到 0.5% 写「<1」", () => {
    expect(budgetLeft(80.6, "已用完")).toEqual({ value: "81", unit: "%" });
    expect(budgetLeftText(100, "已用完")).toBe("100%");
    expect(budgetLeftText(0.3, "已用完")).toBe("<1%");
  });
});
