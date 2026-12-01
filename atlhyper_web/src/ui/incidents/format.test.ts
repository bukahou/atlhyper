import { describe, expect, it } from "vitest";
import { durationLabel, isActive } from "./format";

const u = { s: "{n} 秒", m: "{n} 分钟", h: "{h} 小时 {m} 分钟", d: "{d} 天 {h} 小时" };

describe("durationLabel", () => {
  it("按大小换单位", () => {
    expect(durationLabel(42, u)).toBe("42 秒");
    expect(durationLabel(540, u)).toBe("9 分钟");
    expect(durationLabel(3 * 3600 + 25 * 60, u)).toBe("3 小时 25 分钟");
    expect(durationLabel(2 * 86400 + 5 * 3600, u)).toBe("2 天 5 小时");
  });
});

describe("isActive", () => {
  it("警告与事件中算进行中，恢复观察与已恢复不算", () => {
    expect(isActive("warning")).toBe(true);
    expect(isActive("incident")).toBe(true);
    expect(isActive("recovery")).toBe(false);
    expect(isActive("stable")).toBe(false);
  });
});
