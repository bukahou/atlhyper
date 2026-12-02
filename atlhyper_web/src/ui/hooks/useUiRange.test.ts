import { describe, expect, it } from "vitest";
import { CUSTOM_RANGE_TTL_MS, customRangeValue, parseUiRange } from "./useUiRange";

describe("parseUiRange", () => {
  const saved = Date.parse("2026-11-30T06:00:00Z");
  it("预设原样；自定义拆成起止；读不懂的落到 1 小时", () => {
    expect(parseUiRange("24h")).toEqual({ kind: "preset", preset: "24h" });
    expect(parseUiRange(customRangeValue("2026-11-30T04:32:00Z", "2026-11-30T05:32:00Z", saved), saved + 60_000)).toEqual({ kind: "custom", from: "2026-11-30T04:32:00Z", to: "2026-11-30T05:32:00Z" });
    expect(parseUiRange(customRangeValue("yesterday", "now", saved), saved)).toEqual({ kind: "preset", preset: "1h" });
    expect(parseUiRange("90d")).toEqual({ kind: "preset", preset: "1h" });
  });
  it("自定义选定后超过有效期（或没记选定时刻的旧值）回到 1 小时", () => {
    const v = customRangeValue("2026-11-30T04:32:00Z", "2026-11-30T05:32:00Z", saved);
    expect(parseUiRange(v, saved + CUSTOM_RANGE_TTL_MS).kind).toBe("custom");
    expect(parseUiRange(v, saved + CUSTOM_RANGE_TTL_MS + 1)).toEqual({ kind: "preset", preset: "1h" });
    expect(parseUiRange("custom:2026-11-30T04:32:00Z~2026-11-30T05:32:00Z", saved)).toEqual({ kind: "preset", preset: "1h" });
  });
});
