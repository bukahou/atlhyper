import { describe, expect, it } from "vitest";
import type { RoleBudget } from "@/api/ai-provider";
import { budgetChangesFromDraft, budgetDraftFrom, budgetDraftProblems, roleAutoTrigger } from "./ai-budget-form";

const budget: RoleBudget = {
  role: "analysis", dailyInputTokenLimit: 0, dailyOutputTokenLimit: 0, dailyCallLimit: 20,
  dailyInputTokensUsed: 1, dailyOutputTokensUsed: 1, dailyCallsUsed: 1, dailyCacheReadTokensUsed: 1,
  monthlyInputTokenLimit: 2_000_000, monthlyOutputTokenLimit: 0, monthlyCallLimit: 200,
  monthlyInputTokensUsed: 5, monthlyOutputTokensUsed: 5, monthlyCallsUsed: 5, monthlyCacheReadTokensUsed: 5, monthlyInputTone: "", monthlyOutputTone: "",
  autoTriggerMinSeverity: "high", autoTriggerMode: "auto", fallbackProviderId: 3, provider: null,
};

describe("AI 预算表单", () => {
  it("只有后台分析与深度分析会被自动触发；触发方式只对深度分析有效", () => {
    expect(roleAutoTrigger("chat")).toEqual({ severity: false, mode: false });
    expect(roleAutoTrigger("background")).toEqual({ severity: true, mode: false });
    expect(roleAutoTrigger("analysis")).toEqual({ severity: true, mode: true });
  });
  it("上限必须是非负整数", () => {
    const d = budgetDraftFrom(budget);
    expect(budgetDraftProblems(d, "analysis")).toEqual([]);
    expect(budgetDraftProblems({ ...d, limits: { ...d.limits, dailyCallLimit: "-1", monthlyCallLimit: "1.5" } }, "analysis")).toEqual(["monthlyCallLimit", "dailyCallLimit"]);
  });
  it("定时触发时两个时间都要填对", () => {
    const d = { ...budgetDraftFrom(budget), autoTriggerMode: "schedule" as const, scheduleStartTime: "22:00", scheduleEndTime: "" };
    expect(budgetDraftProblems(d, "analysis")).toEqual(["scheduleIncomplete"]);
    expect(budgetDraftProblems(d, "background")).toEqual([]);
  });
  it("请求体只带这个用途用得到的字段；不用降级模型时传 null", () => {
    const d = { ...budgetDraftFrom(budget), fallbackProviderId: null };
    const chat = budgetChangesFromDraft(d, "chat");
    expect(chat).not.toHaveProperty("autoTriggerMinSeverity");
    expect(chat).not.toHaveProperty("autoTriggerMode");
    expect(chat.fallbackProviderId).toBeNull();
    expect(chat.monthlyInputTokenLimit).toBe(2_000_000);
    expect(budgetChangesFromDraft(d, "background")).toMatchObject({ autoTriggerMinSeverity: "high" });
    expect(budgetChangesFromDraft(d, "background")).not.toHaveProperty("autoTriggerMode");
    expect(budgetChangesFromDraft({ ...d, autoTriggerMode: "schedule", scheduleStartTime: "22:00", scheduleEndTime: "06:00" }, "analysis")).toMatchObject({ autoTriggerMode: "schedule", scheduleStartTime: "22:00", scheduleEndTime: "06:00" });
  });
});
