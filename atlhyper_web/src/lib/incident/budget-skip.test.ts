import { describe, expect, it } from "vitest";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { budgetSkipText } from "./budget-skip";
import { fill } from "@/ui/format/template";

const rolesZh = { chat: "调查（提问）", analysis: "深度分析", background: "事件摘要" };
const rolesJa = { chat: "調査（質問）", analysis: "詳細分析", background: "インシデント要約" };
const daily = { role: "analysis", period: "daily" as const, limit: "calls" as const, resetsAt: "2026-12-09T00:00:00Z" };
const monthly = { role: "background", period: "monthly" as const, limit: "output_tokens" as const, resetsAt: "2027-01-01T00:00:00Z" };

describe("budgetSkipText", () => {
  it("时间线里额度用完那一条：哪个用途、每天 / 每月、哪一项、什么时候恢复（中日文）", () => {
    expect(budgetSkipText(daily, zhIncidentDetail, rolesZh, () => "12-09 09:00")).toBe(
      "额度用完了，没有自动调查（「深度分析」每天的调用次数上限，12-09 09:00 恢复；恢复后不会自动补查）",
    );
    expect(budgetSkipText(monthly, zhIncidentDetail, rolesZh, () => "1/1")).toBe(
      "额度用完了，没有自动调查（「事件摘要」每月的输出 token 上限，1/1 恢复；恢复后不会自动补查）",
    );
    expect(budgetSkipText(daily, jaIncidentDetail, rolesJa, () => "12-09 09:00")).toBe(
      "利用枠を使い切ったため自動調査していません（「詳細分析」の 1 日の呼び出し回数の上限。12-09 09:00 に回復します。回復後に自動で調査し直すことはありません）",
    );
  });

  it("不认识的用途照原样写", () => {
    expect(budgetSkipText({ ...daily, role: "x" }, zhIncidentDetail, rolesZh, () => "t")).toContain("「x」");
  });

  it("调查卡上「还没查过」那里写明是额度用完", () => {
    const reason = budgetSkipText(daily, zhIncidentDetail, rolesZh, () => "12-09 09:00");
    expect(fill(incidentsZh.investigation.noneBudget, { reason })).toBe(
      "这起事件还没有调查过：额度用完了，没有自动调查（「深度分析」每天的调用次数上限，12-09 09:00 恢复；恢复后不会自动补查）",
    );
    expect(fill(incidentsJa.investigation.noneBudget, { reason: "R" })).toBe("このインシデントはまだ調査していません：R");
  });
});
