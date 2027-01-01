import { describe, expect, it } from "vitest";
import { compactNumber, coresFromMilli, formatBytes, grouped, msText, rpsText } from "./number";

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

describe("msText / rpsText", () => {
  const u = { ms: "{n} 毫秒", s: "{n} 秒" };
  it("毫秒与秒", () => {
    expect(msText(286.4, u)).toBe("286 毫秒");
    expect(msText(1820, u)).toBe("1.82 秒");
    expect(msText(12500, u)).toBe("12.5 秒");
  });
  it("有但不到 1 毫秒写「<1」，不写成 0", () => {
    expect(msText(0.28, u)).toBe("<1 毫秒");
    expect(msText(0.6, u)).toBe("1 毫秒");
    expect(msText(0, u)).toBe("0 毫秒");
  });
  it("每秒请求数", () => {
    expect(rpsText(0.25, "{n}/秒")).toBe("0.3/秒");
    expect(rpsText(91.4, "{n}/秒")).toBe("91/秒");
    expect(rpsText(1240, "{n}/秒")).toBe("1.2K/秒");
    expect(rpsText(0.0054, "{n}/秒")).toBe("<0.1/秒");
    expect(rpsText(0, "{n}/秒")).toBe("0/秒");
  });
});

describe("coresFromMilli", () => {
  it("毫核换成核数（文案里的单位是「核」，不再写成 10m 核）", () => {
    expect(coresFromMilli(10)).toBe("0.01");
    expect(coresFromMilli(5)).toBe("0.005");
    expect(coresFromMilli(250)).toBe("0.25");
    expect(coresFromMilli(1000)).toBe("1");
    expect(coresFromMilli(8825)).toBe("8.83");
    expect(coresFromMilli(1500)).toBe("1.5");
    expect(coresFromMilli(0)).toBe("0");
  });
});

describe("formatBytes", () => {
  it("按 1024 进位，单位写 KiB / MiB / GiB（与 K8s 的 Mi / Gi 是同一个东西）", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(1536)).toBe("1.5 KiB");
    expect(formatBytes(16 * 1024 ** 2)).toBe("16 MiB");
    expect(formatBytes(1.5 * 1024 ** 3)).toBe("1.5 GiB");
  });

  it("不到 1 字节的（每秒平均）、少了多少的（负数）、比最大的单位还大的，单位都写得出来", () => {
    expect(formatBytes(0.5)).toBe("0.5 B");
    expect(formatBytes(0.001)).toBe("0 B");
    expect(formatBytes(-1536)).toBe("-1.5 KiB");
    expect(formatBytes(2048 * 1024 ** 5)).toBe("2048 PiB");
  });
});
