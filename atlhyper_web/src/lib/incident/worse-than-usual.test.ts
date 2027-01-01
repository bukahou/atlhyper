import { describe, expect, it } from "vitest";
import { worseEn, worseJa, worseZh } from "@/i18n/locales/worse-than-usual";
import type { WorseThanUsual } from "@/types/incident-view";
import { levelText, worseOperationText, worseText } from "./worse-than-usual";

const units = { ms: "{n} ms", s: "{n} s" };
const slow: WorseThanUsual = { unit: "ms", now: 480, sameTime: 240, days: 7, earlier: 231, since: "2026-12-20T02:05:00Z" };

describe("比平时差的几个数写成一句", () => {
  it("现在、前几天这个时候、变差之前、从什么时候起都写出来，三种语言都没有剩下的占位", () => {
    const zh = worseText(slow, worseZh, units, "02:05");
    expect(zh).toBe("P95 480 ms；平时：前 7 天这个时候最高 240 ms，变差之前的几小时 231 ms；从 02:05 起一直没好");
    for (const copy of [worseZh, worseJa, worseEn]) {
      for (const u of [slow, { ...slow, unit: "percent" as const, now: 3.04 }, { ...slow, unit: "per_minute" as const, now: 0 }, { ...slow, unit: "per_5m" as const }, { ...slow, now: null }]) {
        const text = worseText(u, copy, units, "02:05");
        expect(text).not.toMatch(/[{}]|null|NaN/);
        expect(text).toContain("02:05");
      }
    }
  });

  it("错误率带百分号；只有一边可比时只写那一边", () => {
    expect(worseText({ ...slow, unit: "percent", now: 3.04, sameTime: 0.234, earlier: null }, worseZh, units, "02:05")).toBe("错误率 3%；平时：前 7 天这个时候最高 0.23%；从 02:05 起一直没好");
  });

  it("请求少了：平时取低的；英文一天写单数", () => {
    const none: WorseThanUsual = { unit: "per_minute", now: 0, sameTime: 75.4, days: 1, earlier: 90, since: slow.since };
    expect(worseText(none, worseZh, units, "02:05")).toContain("每分钟 0 个请求；平时：前 1 天这个时候至少 75");
    expect(worseText(none, worseEn, units, "02:05")).toBe("0 requests per minute. Usually at least 75 at this time over the last 1 day, 90 in the hours before it got worse. Not back to normal since 02:05");
  });

  it("主要是哪个接口比自己平时差：名字、现在、它自己平时；以前没见过的写明；说不出是哪个时没有这一句", () => {
    const op = { name: "POST /orders", sharePercent: 30, now: 1400, usual: 180 };
    expect(worseOperationText({ ...slow, operation: op }, worseZh, units)).toBe("主要是接口 POST /orders（占请求的 30%）：现在 1.4 s，平时 180 ms");
    expect(worseOperationText({ ...slow, unit: "percent", operation: { ...op, now: 41, usual: 0.12 } }, worseZh, units)).toBe("主要是接口 POST /orders（占请求的 30%）：现在 41%，平时 0.12%");
    expect(worseOperationText({ ...slow, operation: { ...op, sharePercent: 0.4, usual: null } }, worseZh, units)).toBe("主要是接口 POST /orders（占请求的 0.4%）：现在 1.4 s，以前没见过这个接口");
    expect(worseOperationText({ ...slow, operation: { ...op, usual: null, seldom: 2 } }, worseZh, units)).toBe("主要是接口 POST /orders（占请求的 30%）：现在 1.4 s，平时很少用，之前只来过 2 次");
    for (const copy of [worseJa, worseEn]) expect(worseOperationText({ ...slow, operation: op }, copy, units)).toContain("POST /orders");
    expect(worseOperationText({ ...slow, operation: undefined }, worseZh, units)).toBe("");
  });

  it("慢的只是一个接口：几个数都写明是它的、占请求的百分之几，后面说整个服务看不出来", () => {
    const op = { name: "POST /login", sharePercent: 4.2, now: 3600, usual: 1700 };
    const only: WorseThanUsual = { ...slow, now: 3600, sameTime: 1700, earlier: 1640, operation: op, onlyOperation: true };
    expect(worseText(only, worseZh, units, "02:05")).toBe("接口 POST /login（占请求的 4%）的 P95 3.6 s；平时：前 7 天这个时候最高 1.7 s，变差之前的几小时 1.64 s；从 02:05 起一直没好");
    expect(worseOperationText(only, worseZh, units)).toBe("整个服务的 P95 看不出变慢");
    expect(levelText(only, worseZh, units)).toBe("接口 POST /login（占请求的 4%）的 P95 3.6 s");
    expect(levelText(only, worseEn, units)).toBe("P95 3.6 s on endpoint POST /login (4% of requests)");
    expect(levelText(only, worseJa, units)).toBe("エンドポイント POST /login（リクエストの 4%）の P95 3.6 s");
    expect(levelText({ ...only, onlyOperation: false }, worseZh, units)).toBe("P95 3.6 s");
  });
});
