import { describe, expect, it } from "vitest";
import { ago, clockText, crossesDays, enteredSecondsText, rangeText, shortDateTime, spanText, windowText } from "./time";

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

describe("spanText", () => {
  const text = { minutes: "{n} 分钟", hours: "{n} 小时", days: "{n} 天" };
  it("取最大的整单位；不到一分钟按一分钟", () => {
    expect(spanText(20, text)).toBe("1 分钟");
    expect(spanText(3599, text)).toBe("59 分钟");
    expect(spanText(3600 * 5 + 10, text)).toBe("5 小时");
    expect(spanText(86400 * 12 + 3600, text)).toBe("12 天");
  });
});

describe("windowText", () => {
  const text = { minutes: "{n} 分钟", hours: "{n} 小时", days: "{n} 天" };
  it.each([
    [900, "15 分钟"],
    [3600, "1 小时"],
    [86400, "24 小时"],
    [604800, "7 天"],
    [5400, "90 分钟"],
    [3 * 86400 + 3600, "73 小时"],
  ])("%d 秒 → %s", (sec, want) => expect(windowText(sec, text)).toBe(want));
});

describe("enteredSecondsText", () => {
  const units = { seconds: "{n} 秒", minutes: "{n} 分钟", hours: "{n} 小时", days: "{n} 天" };
  it.each([
    [45, "45 秒"],
    [300, "5 分钟"],
    [330, "330 秒"],
    [3599, "3599 秒"],
    [3600, "1 小时"],
    [5400, "90 分钟"],
    [86400, "1 天"],
    [129600, "36 小时"],
    [604800, "7 天"],
  ])("%s → %s", (seconds, want) => expect(enteredSecondsText(seconds, units)).toBe(want));
});

describe("英文的单位", () => {
  const en = { justNow: "just now", seconds: "{n}s ago", minutes: "{n} min ago", hours: "{n}h ago", days: "{n} {n|day|days} ago" };
  const span = { minutes: "{n} min", hours: "{n}h", days: "{n} {n|day|days}" };
  it("天数分单复数，其余用缩写", () => {
    expect(ago("2026-11-30T05:20:00Z", now, en)).toBe("12 min ago");
    expect(ago("2026-11-29T05:32:00Z", now, en)).toBe("1 day ago");
    expect(ago("2026-11-27T05:32:00Z", now, en)).toBe("3 days ago");
    expect(spanText(86400, span)).toBe("1 day");
    expect(windowText(604800, span)).toBe("7 days");
    expect(windowText(3600, span)).toBe("1h");
  });
});

describe("跨天的时间轴带日期", () => {
  const at = (h: number, m = 0) => new Date(2026, 11, 3, h, m).getTime(); // 本地时间 12-03
  it("起止不在同一天时要带日期", () => {
    expect(crossesDays(at(1), at(23))).toBe(false);
    expect(crossesDays(at(20), at(20) + 7 * 86400_000)).toBe(true);
    expect(crossesDays(at(23, 30), at(23, 30) + 3600_000)).toBe(true);
  });
  it("刻度：跨天写月-日 时:分，否则只写时:分", () => {
    expect(clockText(at(13, 45), false)).toBe("13:45");
    expect(clockText(at(13, 45), true)).toBe("12-03 13:45");
  });
});

describe("一段时间的起止", () => {
  const local = (y: number, mo: number, d: number, h: number, mi = 0) => new Date(y, mo - 1, d, h, mi).toISOString();
  it("同一天：日期只写一次", () => {
    expect(rangeText(local(2026, 12, 4, 3), local(2026, 12, 4, 9))).toBe("12-04 03:00–09:00");
  });
  it("跨天：两头都带日期", () => {
    expect(rangeText(local(2026, 12, 3, 21), local(2026, 12, 4, 3))).toBe("12-03 21:00 – 12-04 03:00");
  });
});
