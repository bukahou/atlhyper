import { describe, expect, it } from "vitest";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import type { components } from "@/types/api.gen";

type SkipReason = components["schemas"]["InvestigationSkip"]["reason"];

// 规格里的每个原因都有中日文的一句（新增的 weak_signal 在内）；daily_cap 另有按对象算的那一句
const reasons: Record<SkipReason, true> = {
  interval: true, daily_cap: true, grouped: true, budget: true, test_tool: true, same_trigger: true, linked: true, weak_signal: true, quick_recovery: true, expected: true, fresh_conclusion: true,
  queue_auto_off: true, queue_not_due: true, queue_closed: true,
};

describe("时间线「没有自动调查」的原因", () => {
  it("每个原因都有中日文", () => {
    for (const reason of Object.keys(reasons)) {
      expect(zhIncidentDetail.timelineInvestigationSkipped[reason], reason).toBeTruthy();
      expect(jaIncidentDetail.timelineInvestigationSkipped[reason], reason).toBeTruthy();
    }
    expect(zhIncidentDetail.timelineInvestigationSkipped.weak_signal).toContain("只有一个弱信号");
  });
});
