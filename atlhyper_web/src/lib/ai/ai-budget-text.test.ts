import { describe, expect, it } from "vitest";
import { budgetExhaustedText } from "./ai-budget-text";

const texts = { budgetExhausted: "「{role}」的 AI 额度用完了（{period}），{time} 恢复", budgetPeriods: { daily: "每天的额度", monthly: "每月的额度" } };

describe("budgetExhaustedText", () => {
  it("写清是哪个用途、哪个周期、什么时候恢复", () => {
    const got = budgetExhaustedText({ role: "chat", period: "daily", limit: "calls", resetsAt: "2026-12-07T00:00:00Z" }, texts, { chat: "调查（提问）" }, () => "12-07 09:00");
    expect(got).toBe("「调查（提问）」的 AI 额度用完了（每天的额度），12-07 09:00 恢复");
  });
  it("没登记的用途照原值", () => {
    expect(budgetExhaustedText({ role: "x", period: "monthly", limit: "calls", resetsAt: "2027-01-01T00:00:00Z" }, texts, {}, () => "1/1")).toBe("「x」的 AI 额度用完了（每月的额度），1/1 恢复");
  });
});
