import { describe, expect, it } from "vitest";
import { compactNumber, grouped } from "./number";

describe("数字写法", () => {
  it("大数用 K / M / B，保留一位小数，去掉多余的 0", () => {
    expect(compactNumber(999)).toBe("999");
    expect(compactNumber(1000)).toBe("1K");
    expect(compactNumber(1250)).toBe("1.3K");
    expect(compactNumber(620_000)).toBe("620K");
    expect(compactNumber(1_200_000)).toBe("1.2M");
    expect(compactNumber(5_000_000_000)).toBe("5B");
  });
  it("千分位", () => {
    expect(grouped(2000)).toBe("2,000");
    expect(grouped(0)).toBe("0");
  });
});
