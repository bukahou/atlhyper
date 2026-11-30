import { describe, expect, it } from "vitest";
import { ago, shortDateTime } from "./time";

const text = { justNow: "刚刚", seconds: "{n} 秒前", minutes: "{n} 分钟前", hours: "{n} 小时前", days: "{n} 天前" };
const now = new Date("2026-11-30T05:32:00Z");

describe("ago", () => {
  it.each([
    ["2026-11-30T05:31:58Z", "刚刚"],
    ["2026-11-30T05:31:48Z", "12 秒前"],
    ["2026-11-30T05:20:00Z", "12 分钟前"],
    ["2026-11-30T02:32:00Z", "3 小时前"],
    ["2026-11-27T05:32:00Z", "3 天前"],
  ])("%s → %s", (iso, want) => expect(ago(iso, now, text)).toBe(want));

  it("没有时间或时间读不懂时为空", () => {
    expect(ago("", now, text)).toBe("");
    expect(ago("yesterday", now, text)).toBe("");
  });
});

describe("shortDateTime", () => {
  it("同一年不写年份，跨年写", () => {
    expect(shortDateTime("2026-11-28T07:02:00Z", now)).toMatch(/^11-28 \d\d:02$/);
    expect(shortDateTime("2025-12-31T00:00:00Z", now)).toMatch(/^2025-12-31 /);
  });
});
