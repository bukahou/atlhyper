import { describe, expect, it } from "vitest";
import type { SLOErrorBucket } from "@/api/slo";
import { sloEn } from "@/i18n/locales/ui-slo-en";
import { sloZh } from "@/i18n/locales/ui-slo-zh";
import { zh } from "@/i18n/locales/zh";
import type { DomainSLOListResponseV2, DomainSLOV2 } from "@/types/slo";
import { dataSpanText, errorSlots, viewedText } from "./view-window";

const units = { ...zh.ui.services.units, delay: zh.ui.incidents.chain.delay };
const DAY = 86400;
const now = new Date("2026-12-31T03:00:00Z");

const day = (n: number, errors5xx = 0) => ({ from: `2026-12-${String(n).padStart(2, "0")}T00:00:00Z`, to: `2026-12-${String(n + 1).padStart(2, "0")}T00:00:00Z`, errors5xx, errors4xx: 0, requests: 100, sharePct: 0 }) as SLOErrorBucket;

describe("errorSlots：按时刻摆", () => {
  it("中间没有数的日子也占一格，不把后面的往前挤", () => {
    const slots = errorSlots([day(1), day(2, 3), day(6, 1)], DAY);
    expect(slots.map((s) => s.bucket?.errors5xx ?? null)).toEqual([0, 3, null, null, null, 1]);
    expect(slots.map((s) => Date.parse(s.from))).toEqual([1, 2, 3, 4, 5, 6].map((n) => Date.UTC(2026, 11, n)));
  });
  it("一格挨着一格的原样；一格都没有时为空", () => {
    expect(errorSlots([day(1), day(2)], DAY).map((s) => s.bucket)).toEqual([day(1), day(2)]);
    expect(errorSlots([], DAY)).toEqual([]);
  });
});

describe("dataSpanText：有多久的数据", () => {
  it("两天以上写天（不满一天的零头不算），更短的写小时", () => {
    expect([7 * DAY, 6.9 * DAY, 2 * DAY].map((s) => dataSpanText(s, sloZh, units.delay))).toEqual(["7 天", "6 天", "2 天"]);
    expect(dataSpanText(36 * 3600, sloZh, units.delay)).toBe("36 小时");
    expect(dataSpanText(7 * DAY, sloEn, units.delay)).toBe("7 days");
  });
});

describe("viewedText：所选那一段里的读数", () => {
  const summary = { availability: 99.956, p95Latency: 212, totalRequests: 1234567, badRequests: 543, p95Estimated: false };
  const page = (window: string, windowNote = "", heldSeconds: number | null = null, dataFrom: string | null = null) => ({ window, windowNote, heldSeconds, dataFrom }) as DomainSLOListResponseV2;
  const say = (p: DomainSLOListResponseV2, d: DomainSLOV2, s = sloZh) => viewedText(p, d, s, units, now, "");
  const entry = (windowDays: number, s: unknown = summary) => ({ target: { windowDays }, summary: s }) as DomainSLOV2;
  it("看 90 天、按 7 天判：另写这 90 天的成功率、P95 与个数", () => {
    expect(say(page("90d"), entry(7))).toBe("最近 90 天：成功率 99.95%，P95 212 毫秒，共 1,234,567 个请求，失败 543 个。");
  });
  it("换过一档的写明怎么换的；P95 是估的写约", () => {
    expect(say(page("90d", "longest"), entry(7))).toContain("最近 90 天（SLO 最长只看 90 天）：");
    expect(say(page("30d"), entry(7, { ...summary, p95Estimated: true }))).toContain("P95 约 212 毫秒");
  });
  it("看的就是判的那一段时上面已经写着，不再写；7 天以内的不写", () => {
    expect(say(page("30d"), entry(30))).toBe("");
    expect(say(page("24h"), entry(7))).toBe("");
  });
  it("那一段里没有数：不编", () => {
    expect(say(page("90d"), entry(7, null))).toBe("最近 90 天：没有请求。");
  });
  it("存着的不满：接着写有多久、从哪一刻起；一点都没有存下时不说成没有请求", () => {
    expect(say(page("90d", "", 7 * DAY, "2026-12-25T00:00:00Z"), entry(7))).toMatch(/失败 543 个。只有 7 天的数据，从 12-25 \d\d:\d\d 起。$/);
    expect(say(page("90d", "", 0), entry(7, null))).toBe("最近 90 天：还没有存下数。");
  });
  it("30 天、90 天在三种语言里都有写法", () => {
    for (const s of [sloZh, sloEn]) for (const w of ["30d", "90d"]) expect(say(page(w), entry(7), s)).not.toMatch(/30d|90d|[{}]|undefined/);
  });
});
