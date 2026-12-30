import { describe, expect, it } from "vitest";
import { zh } from "@/i18n/locales/zh";
import { availabilityText, budgetLeft, budgetLeftText, msPair, targetSpanText } from "./budget";

describe("还能错的剩多少的写法", () => {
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

describe("目标窗口的写法", () => {
  const t = { days: "{n} 天", mixed: "各自的目标窗口" };
  it("各网址一样时写天数，不一样（0）时写 mixed 那句", () => {
    expect(targetSpanText(7, t)).toBe("7 天");
    expect(targetSpanText(0, t)).toBe("各自的目标窗口");
  });
});

describe("成功率", () => {
  it("往下舍到两位：差一点没达标的不写成和目标一样", () => {
    expect(availabilityText(99.8951)).toBe("99.89%");
    expect(availabilityText(99.99999)).toBe("99.99%");
  });
  it("本来就是两位的、整的照写", () => {
    for (const [v, text] of [[99.99, "99.99%"], [99.9, "99.9%"], [100, "100%"], [97.17, "97.17%"], [0.29, "0.29%"]] as const) expect(availabilityText(v)).toBe(text);
  });
});

describe("现在 / 目标", () => {
  const units = zh.ui.services.units;
  it("单位一样时只在后面写一次，不一样时各写各的", () => {
    expect(msPair(211, 300, units)).toEqual({ now: "211", target: "300 毫秒" });
    const slow = msPair(1240, 300, units);
    expect(slow.now).toContain(" 秒");
    expect(slow.target).toBe("300 毫秒");
  });
});
