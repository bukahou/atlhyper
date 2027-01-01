import { describe, expect, it } from "vitest";
import { ja } from "@/i18n/locales/ja";
import { zh } from "@/i18n/locales/zh";
import { fill } from "@/lib/format/template";
import { windowText } from "@/lib/format/time";
import { rangeSeconds } from "./LoadingLines";

describe("加载中说在查多长的一段", () => {
  it("预设与自定义都算得出长度", () => {
    expect(rangeSeconds({ kind: "preset", preset: "7d" })).toBe(7 * 86400);
    expect(rangeSeconds({ kind: "custom", from: "2026-12-10T00:00:00Z", to: "2026-12-10T06:30:00Z" })).toBe(6.5 * 3600);
  });
  it("两种语言都把长度写进句子", () => {
    for (const t of [zh, ja]) expect(fill(t.ui.states.loadingRange, { span: windowText(7 * 86400, t.ui.time.span) })).toMatch(/7/);
    expect(fill(zh.ui.states.loadingRange, { span: windowText(7 * 86400, zh.ui.time.span) })).toBe("正在查 7 天的数据，时间范围长的要多等几秒");
  });
});
