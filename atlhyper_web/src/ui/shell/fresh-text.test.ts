import { describe, expect, it } from "vitest";
import { silentServicesText } from "./fresh-text";

const texts = { silentServices: "这几个服务的日志可能断了：{list}", silentServiceItem: "{service}（{ago}，平时最长空档 {gap}）", silentServiceSep: "、" };
const agoText = { justNow: "刚刚", seconds: "{n} 秒前", minutes: "{n} 分钟前", hours: "{n} 小时前", days: "{n} 天前" };
const units = { s: "{n} 秒", m: "{n} 分钟", h: "{h} 小时 {m} 分钟", hOnly: "{h} 小时", d: "{d} 天 {h} 小时", dOnly: "{d} 天" };

describe("日志可能断了的服务（后端判好、给服务与时刻）", () => {
  it("写成一句：服务、多久之前、平时最长空档", () => {
    const now = new Date("2026-12-18T10:00:00Z");
    const text = silentServicesText([{ service: "shop/checkout", lastDataAt: "2026-12-18T09:30:00Z", usualGapSeconds: 300 }], now, texts, agoText as never, units);
    expect(text).toContain("shop/checkout");
    expect(text).toContain("5 分钟");
  });
  it("没有时为空串", () => {
    expect(silentServicesText([], new Date(), texts, agoText as never, units)).toBe("");
    expect(silentServicesText(undefined, new Date(), texts, agoText as never, units)).toBe("");
  });
});
