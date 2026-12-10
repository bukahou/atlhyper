import { describe, expect, it } from "vitest";
import { servicesJa } from "@/i18n/locales/ui-services-ja";
import { servicesZh } from "@/i18n/locales/ui-services-zh";
import { metricValueText, usualRangeText } from "./usual-range";

const zh = { texts: servicesZh.detail.abnormal, units: servicesZh.units };
const ja = { texts: servicesJa.detail.abnormal, units: servicesJa.units };
const range = (unit: string, low: number, high: number, lang = zh) => usualRangeText({ unit, low, high }, lang.texts, lang.units);

describe("「平时的范围」的写法", () => {
  it("请求量两端都不到 0.1/秒：整句写「平时不到 0.1/秒」，不写「<0.1/秒 – <0.1/秒」", () => {
    expect(range("rps", 0.00189, 0.00255)).toBe("平时不到 0.1/秒");
    expect(range("rps", 0, 0.0025)).toBe("平时不到 0.1/秒"); // 下沿 0 也算不到
    expect(range("rps", 0.00189, 0.00255, ja)).toBe("普段は 0.1/秒 未満");
  });
  it("毫秒两端都不到 1 毫秒：整句写「平时不到 1 毫秒」", () => {
    expect(range("ms", 0.14, 0.36)).toBe("平时不到 1 毫秒");
    expect(range("ms", 0, 0.3, ja)).toBe("普段は 1 ms 未満");
  });
  it("有一端够得上时照旧写两端", () => {
    expect(range("rps", 0.00189, 0.148)).toBe("平时在 <0.1/秒 – 0.1/秒");
    expect(range("ms", 0.14, 0.6)).toBe("平时在 <1 毫秒 – 1 毫秒");
    expect(range("ms", 120, 180)).toBe("平时在 120 毫秒 – 180 毫秒");
    expect(range("pct", 0, 1.5)).toBe("平时在 0% – 1.5%");
    expect(range("rps", 0.00189, 0.00255, ja)).not.toContain("–");
    expect(range("rps", 2, 5, ja)).toBe("普段は 2/秒 – 5/秒");
  });
  it("两端都是 0 时不说「不到」", () => {
    expect(range("rps", 0, 0)).toBe("平时在 0/秒 – 0/秒");
  });
});

describe("服务指标的一个值", () => {
  it("按单位写", () => {
    expect(metricValueText("pct", 1.234, zh.units)).toBe("1.23%");
    expect(metricValueText("ms", 0.28, zh.units)).toBe("<1 毫秒");
    expect(metricValueText("rps", 0.002, zh.units)).toBe("<0.1/秒");
    expect(metricValueText("bytes", 1536, zh.units)).toBe("2 KiB");
    expect(metricValueText("count", 41.6, zh.units)).toBe("42");
  });
});
