import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import type { IncidentInvestigation } from "@/api/aiops";
import { investigationFailureReason } from "./investigation-failure";

type Failure = Pick<IncidentInvestigation, "errorCode" | "reportRejections" | "rejectedParts">;
const byCode = (code?: string) => `code:${code ?? "none"}`;

describe("investigationFailureReason", () => {
  it("交了报告但都被退回：写退回了几次、最后一次哪几栏不合格（按错误码判，不看文案）", () => {
    const x: Failure = { errorCode: "ai_report_rejected", reportRejections: 6, rejectedParts: ["change", "confirmed"] };
    expect(investigationFailureReason(x, incidentsZh.investigation, byCode)).toBe(
      "交的报告被退回了 6 次，最后一次不合格的是：改动（建议里能直接执行的那一项）、证实了。每次交了什么、为什么被退回，见下面的调查过程",
    );
    expect(investigationFailureReason(x, incidentsJa.investigation, byCode)).toContain("6 回");
  });
  it("真的没交（没调交报告的工具）与别的失败：照旧按错误码", () => {
    const noReport: Failure = { errorCode: "ai_no_report", reportRejections: 0, rejectedParts: [] };
    const other: Failure = { errorCode: "", reportRejections: 0, rejectedParts: [] };
    expect(investigationFailureReason(noReport, incidentsZh.investigation, byCode)).toBe("code:ai_no_report");
    expect(investigationFailureReason(other, incidentsZh.investigation, byCode)).toBe("code:none");
  });
  it("每一栏都有中日文叫法", () => {
    const all: Failure["rejectedParts"] = ["summary", "rootCause", "confirmed", "ruledOut", "open", "confidence", "proposals", "change", "structure"];
    for (const part of all) {
      expect(incidentsZh.investigation.parts[part]).toBeTruthy();
      expect(incidentsJa.investigation.parts[part]).toBeTruthy();
    }
  });
});
