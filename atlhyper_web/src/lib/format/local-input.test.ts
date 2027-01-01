import { describe, expect, it } from "vitest";
import { parseLocalInputValue, toLocalInputValue } from "./local-input";

// 用本地时间构造，测试不依赖运行机器的时区
const NOW = new Date(2026, 10, 15, 20, 0, 0);

describe("toLocalInputValue / parseLocalInputValue", () => {
  it("写成 datetime-local 认的形式：本地时间、精确到分钟、各段补零", () => {
    expect(toLocalInputValue(new Date(2026, 0, 5, 3, 7, 59))).toBe("2026-01-05T03:07");
  });

  it("写出去再读回来是同一分钟", () => {
    expect(parseLocalInputValue(toLocalInputValue(NOW))?.getTime()).toBe(NOW.getTime());
  });

  it.each(["", "2026-11-15", "20:00", "not a date", "2026-13-40T99:99"])("%j 读不出时刻", (localValue) => {
    expect(parseLocalInputValue(localValue)).toBeNull();
  });
});
