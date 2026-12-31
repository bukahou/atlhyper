import { describe, expect, it } from "vitest";
import { CUSTOM_RANGE_TTL_MS, customRangeValue, fixedRangeOf, longRangeParams, parseUiRange, shownRange, startsBeforeEarliest, uiRangeWindow, withinWeek } from "./useUiRange";

describe("parseUiRange", () => {
  const saved = Date.parse("2026-11-30T06:00:00Z");
  it("预设原样；自定义拆成起止；读不懂的落到 1 小时", () => {
    expect(parseUiRange("24h")).toEqual({ kind: "preset", preset: "24h" });
    expect(parseUiRange(customRangeValue("2026-11-30T04:32:00Z", "2026-11-30T05:32:00Z", saved), saved + 60_000)).toEqual({ kind: "custom", from: "2026-11-30T04:32:00Z", to: "2026-11-30T05:32:00Z" });
    expect(parseUiRange(customRangeValue("yesterday", "now", saved), saved)).toEqual({ kind: "preset", preset: "1h" });
    expect(parseUiRange("30d")).toEqual({ kind: "preset", preset: "1h" });
  });
  it("90 天、1 年认得", () => {
    expect([parseUiRange("90d"), parseUiRange("1y")]).toEqual([{ kind: "preset", preset: "90d" }, { kind: "preset", preset: "1y" }]);
  });
  it("自定义选定后超过有效期（或没记选定时刻的旧值）回到 1 小时", () => {
    const v = customRangeValue("2026-11-30T04:32:00Z", "2026-11-30T05:32:00Z", saved);
    expect(parseUiRange(v, saved + CUSTOM_RANGE_TTL_MS).kind).toBe("custom");
    expect(parseUiRange(v, saved + CUSTOM_RANGE_TTL_MS + 1)).toEqual({ kind: "preset", preset: "1h" });
    expect(parseUiRange("custom:2026-11-30T04:32:00Z~2026-11-30T05:32:00Z", saved)).toEqual({ kind: "preset", preset: "1h" });
  });
});

describe("90 天、1 年在给不出的页上落回 7 天", () => {
  const custom = { kind: "custom", from: "2026-10-01T00:00:00Z", to: "2026-10-02T00:00:00Z" } as const;
  it("给不出的页：90 天、1 年按 7 天看，别的几档与自己选的一段原样", () => {
    expect((["90d", "1y"] as const).map((preset) => withinWeek({ kind: "preset", preset }))).toEqual([{ kind: "preset", preset: "7d" }, { kind: "preset", preset: "7d" }]);
    expect([withinWeek({ kind: "preset", preset: "15m" }), withinWeek(custom)]).toEqual([{ kind: "preset", preset: "15m" }, custom]);
  });
  it("顶栏：给得出的页出现这两档、按着选的那一档；给不出的页不出现，按着 7 天，并写明落回了", () => {
    const year = { kind: "preset", preset: "1y" } as const;
    expect(shownRange(year, "1y")).toEqual({ range: year, presets: ["15m", "1h", "24h", "7d", "90d", "1y"], fellBack: null });
    expect(shownRange(year, null)).toEqual({ range: { kind: "preset", preset: "7d" }, presets: ["15m", "1h", "24h", "7d"], fellBack: "1y" });
    expect([shownRange({ kind: "preset", preset: "7d" }, null).fellBack, shownRange(custom, null).fellBack]).toEqual([null, null]);
  });
  it("最长只看 90 天的页（SLO）：没有「1 年」，选着 1 年过来时按 90 天看并写明，90 天与自己选的一段原样", () => {
    const [year, quarter] = [{ kind: "preset", preset: "1y" }, { kind: "preset", preset: "90d" }] as const;
    const presets = ["15m", "1h", "24h", "7d", "90d"];
    expect(shownRange(year, "90d")).toEqual({ range: quarter, presets, fellBack: "1y" });
    expect(shownRange(quarter, "90d")).toEqual({ range: quarter, presets, fellBack: null });
    expect(shownRange(custom, "90d")).toEqual({ range: custom, presets, fellBack: null });
  });
});

describe("换成查询参数", () => {
  it("固定的几档传描述，1 年是 365 天；自己选的一段传起止", () => {
    expect((["1h", "7d", "90d", "1y"] as const).map((preset) => longRangeParams({ kind: "preset", preset }))).toEqual([{ since: "1h" }, { since: "7d" }, { since: "90d" }, { since: "365d" }]);
    expect(longRangeParams({ kind: "custom", from: "2026-10-01T00:00:00Z", to: "2026-10-31T00:00:00Z" })).toEqual({ startTime: "2026-10-01T00:00:00Z", endTime: "2026-10-31T00:00:00Z" });
  });
});

describe("顶栏的时间窗与数据保留期", () => {
  const now = Date.parse("2026-12-04T08:00:00Z");
  const earliest = "2026-11-28T10:00:00Z";
  it("预设按现在往前推，自定义照用起止", () => {
    expect(uiRangeWindow({ kind: "preset", preset: "7d" }, now)).toEqual([now - 7 * 86400_000, now]);
    expect(uiRangeWindow({ kind: "custom", from: "2026-12-01T00:00:00Z", to: "2026-12-01T01:00:00Z" }, now)).toEqual([Date.parse("2026-12-01T00:00:00Z"), Date.parse("2026-12-01T01:00:00Z")]);
  });
  it("90 天、1 年的起点是整 90 天、整 365 天前", () => {
    const from = (preset: "90d" | "1y") => (now - uiRangeWindow({ kind: "preset", preset }, now)[0]) / 86400_000;
    expect([from("90d"), from("1y")]).toEqual([90, 365]);
  });
  it("正好选到保留期那么长：「最早的数据」是几秒前取的，不算超出；差得多了照样提示", () => {
    const week = { kind: "preset", preset: "7d" } as const;
    const at = Date.parse("2026-11-30T06:00:00Z");
    expect(startsBeforeEarliest(week, new Date(at - 7 * 86400_000 + 20_000).toISOString(), at)).toBe(false);
    expect(startsBeforeEarliest(week, new Date(at - 7 * 86400_000 + 3600_000).toISOString(), at)).toBe(true);
  });
  it("直接点「7 天」时开始早于最早可查时间也要提示；1 天不早于就不提示；没有最早时间时不提示", () => {
    expect(startsBeforeEarliest({ kind: "preset", preset: "7d" }, earliest, now)).toBe(true);
    expect(startsBeforeEarliest({ kind: "preset", preset: "24h" }, earliest, now)).toBe(false);
    expect(startsBeforeEarliest({ kind: "preset", preset: "7d" }, null, now)).toBe(false);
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
