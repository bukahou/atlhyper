import { describe, expect, it } from "vitest";
import { dayLabel } from "./day-label";

const now = new Date(2026, 1, 1, 0, 5); // 刚过零点
const zh = { today: "今天", yesterday: "昨天" };

describe("变更页的一天", () => {
  it("今天、昨天写出来，再早的只写日期与星期；不是今年的带上年份", () => {
    expect(dayLabel("2026-02-01", now, zh, "zh")).toBe("今天 02-01 周日");
    expect(dayLabel("2026-01-31", now, zh, "zh")).toBe("昨天 01-31 周六");
    expect(dayLabel("2026-01-30", now, zh, "zh")).toBe("01-30 周五");
    expect(dayLabel("2025-12-31", now, zh, "en")).toBe("2025-12-31 Wed");
  });
});
