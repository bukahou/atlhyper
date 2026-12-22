import { describe, expect, it } from "vitest";
import type { BriefKPI, OverviewBrief } from "@/api/insight";
import { uiJa } from "@/i18n/locales/ui-ja";
import { uiZh } from "@/i18n/locales/ui-zh";
import { kpiWindowText } from "./kpi-window";

const win = (minutes: number) => ({ minutes, from: "2026-11-30T04:33:00Z", to: "2026-11-30T05:33:00Z" });
const brief = { window: win(60) } as OverviewBrief;
const kpi = (key: BriefKPI["key"], minutes: number) => ({ key, valueWindow: win(minutes) }) as BriefKPI;

describe("kpiWindowText", () => {
  it("入口的数写后端给的窗口（不写死「最后 1 分钟」）", () => {
    expect(kpiWindowText(kpi("error_rate", 5), brief, uiZh.home)).toBe("数是最近 5 分钟 · 曲线最近 1 小时");
    expect(kpiWindowText(kpi("error_rate", 5), brief, uiJa.home)).toBe("値は直近 5 分 · グラフは直近 1 時間");
  });

  it("风险分的数是现在的读数", () => {
    expect(kpiWindowText(kpi("risk", 0), brief, uiZh.home)).toBe("数是现在的读数 · 曲线最近 1 小时");
    expect(kpiWindowText(kpi("risk", 0), brief, uiJa.home)).toBe("値は現在の値 · グラフは直近 1 時間");
  });
});
