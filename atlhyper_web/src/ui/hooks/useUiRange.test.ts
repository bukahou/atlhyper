import { describe, expect, it } from "vitest";
import { CUSTOM_RANGE_TTL_MS, customRangeValue, fixedRangeOf, parseUiRange, startsBeforeRetention, uiRangeWindow } from "./useUiRange";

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

describe("顶栏的时间窗与数据保留期", () => {
  const now = Date.parse("2026-12-04T08:00:00Z");
  const earliest = "2026-11-28T10:00:00Z";
  it("预设按现在往前推，自定义照用起止", () => {
    expect(uiRangeWindow({ kind: "preset", preset: "7d" }, now)).toEqual([now - 7 * 86400_000, now]);
    expect(uiRangeWindow({ kind: "custom", from: "2026-12-01T00:00:00Z", to: "2026-12-01T01:00:00Z" }, now)).toEqual([Date.parse("2026-12-01T00:00:00Z"), Date.parse("2026-12-01T01:00:00Z")]);
  });
  it("正好选到保留期那么长：「最早的数据」是几秒前取的，不算超出；差得多了照样提示", () => {
    const week = { kind: "preset", preset: "7d" } as const;
    const at = Date.parse("2026-11-30T06:00:00Z");
    expect(startsBeforeRetention(week, new Date(at - 7 * 86400_000 + 20_000).toISOString(), at)).toBe(false);
    expect(startsBeforeRetention(week, new Date(at - 7 * 86400_000 + 3600_000).toISOString(), at)).toBe(true);
  });
  it("直接点「7 天」时开始早于最早可查时间也要提示；1 天不早于就不提示；没有最早时间时不提示", () => {
    expect(startsBeforeRetention({ kind: "preset", preset: "7d" }, earliest, now)).toBe(true);
    expect(startsBeforeRetention({ kind: "preset", preset: "24h" }, earliest, now)).toBe(false);
    expect(startsBeforeRetention({ kind: "preset", preset: "7d" }, null, now)).toBe(false);
  });
});

describe("地址里带的时间段", () => {
  it("起止都合法、起早于止时用它（不跟顶栏）", () => {
    expect(fixedRangeOf("2026-12-03T18:00:00Z", "2026-12-04T00:00:00Z")).toEqual({ kind: "custom", from: "2026-12-03T18:00:00Z", to: "2026-12-04T00:00:00Z" });
  });
  it("缺一个、写错、起不早于止时不算", () => {
    for (const [from, to] of [["", "2026-12-04T00:00:00Z"], ["2026-12-03T18:00:00Z", ""], ["昨天", "2026-12-04T00:00:00Z"], ["2026-12-04T00:00:00Z", "2026-12-04T00:00:00Z"], ["2026-12-04T06:00:00Z", "2026-12-04T00:00:00Z"]]) {
      expect(fixedRangeOf(from, to)).toBeNull();
    }
  });
});
