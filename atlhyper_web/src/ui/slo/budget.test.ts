import { describe, expect, it } from "vitest";
import { budgetLeft, budgetLeftText, targetSpanText, selectedDomain } from "./budget";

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

describe("目标窗口的写法", () => {
  const t = { days: "{n} 天", mixed: "各入口不同" };
  it("各入口一样时写天数，不一样（0）时写 mixed 那句", () => {
    expect(targetSpanText(7, t)).toBe("7 天");
    expect(targetSpanText(0, t)).toBe("各入口不同");
  });
});

describe("selectedDomain", () => {
  const domains = [{ domain: "a.example.com" }, { domain: "b.example.com" }, { domain: "c.example.com" }];
  it("地址里点名的优先", () => {
    expect(selectedDomain(domains, "c.example.com", "b.example.com")?.domain).toBe("c.example.com");
  });
  it("没点名时选后端给的预算最紧的（有数据的里面），不选按字母排第一的", () => {
    expect(selectedDomain(domains, "", "b.example.com")?.domain).toBe("b.example.com");
  });
  it("都没有数据（后端不给最紧的）时退回第一个", () => {
    expect(selectedDomain(domains, "", undefined)?.domain).toBe("a.example.com");
    expect(selectedDomain([], "", undefined)).toBeUndefined();
  });
});
