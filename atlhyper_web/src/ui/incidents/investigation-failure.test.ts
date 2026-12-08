import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import type { IncidentInvestigation } from "@/api/aiops";
import type { IncidentTimelineItem } from "@/types/incident-view";
import { failedTimelineText, investigationFailureReason, lastFailureLines } from "./investigation-failure";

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

describe("lastFailureLines", () => {
  type Last = NonNullable<IncidentInvestigation["lastFailure"]>;
  const base: Last = { errorCode: "ai_budget_exhausted", startedAt: "2026-12-07T15:30:00Z", requestedBy: "bob", note: "看一下 DNS", reportRejections: 0, rejectedParts: [] };
  it("有结论之后再查没查完：写原因（按错误码）、下面仍是哪一次的结论，补充说明不丢", () => {
    const got = lastFailureLines(base, "12-07 22:30", incidentsZh.investigation, byCode);
    expect(got?.head).toBe("最近一次重新调查没有完成：code:ai_budget_exhausted。下面仍是 12-07 22:30 的结论。");
    expect(got?.note).toBe("那一次 bob 补充的说明：看一下 DNS");
    const ja = lastFailureLines(base, "12-07 22:30", incidentsJa.investigation, byCode);
    expect(ja?.head).toContain("code:ai_budget_exhausted");
    expect(ja?.note).toContain("看一下 DNS");
  });
  it("没说明、自动发起的：不写说明；没有失败为 null", () => {
    expect(lastFailureLines({ ...base, note: "", requestedBy: "" }, "t", incidentsZh.investigation, byCode)?.note).toBeNull();
    expect(lastFailureLines({ ...base, requestedBy: "" }, "t", incidentsZh.investigation, byCode)?.note).toBe("那一次补充的说明：看一下 DNS");
    expect(lastFailureLines(null, "t", incidentsZh.investigation, byCode)).toBeNull();
  });
});

describe("failedTimelineText", () => {
  type Failure = NonNullable<IncidentTimelineItem["failure"]>;
  const base: Failure = { role: "analysis", trigger: "manual", auto: false, errorCode: "ai_budget_exhausted", startedAt: "2026-12-08T09:00:00Z", reportRejections: 0, rejectedParts: [] };
  it("人点的：写谁发起的与原因（按错误码翻，不看文案）；中日文", () => {
    expect(failedTimelineText(base, "bob", zhIncidentDetail.timelineInvestigationFailed, byCode, "有人")).toBe("bob 发起的调查没有完成：code:ai_budget_exhausted");
    const ja = failedTimelineText(base, "bob", jaIncidentDetail.timelineInvestigationFailed, byCode, "誰か");
    expect(ja).toContain("bob");
    expect(ja).toContain("code:ai_budget_exhausted");
  });
  it("看不到操作人时（actor 被裁掉）写「有人」；自动的写自动调查", () => {
    expect(failedTimelineText(base, "", zhIncidentDetail.timelineInvestigationFailed, byCode, "有人")).toBe("有人 发起的调查没有完成：code:ai_budget_exhausted");
    const auto: Failure = { ...base, role: "background", trigger: "incident_created", auto: true, errorCode: "ai_timeout" };
    expect(failedTimelineText(auto, null, zhIncidentDetail.timelineInvestigationFailed, byCode, "有人")).toBe("自动调查没有完成：code:ai_timeout");
    expect(failedTimelineText(auto, null, jaIncidentDetail.timelineInvestigationFailed, byCode, "誰か")).toContain("code:ai_timeout");
  });
  it("时间线的种类有中日文叫法", () => {
    expect(zhIncidentDetail.timelineKind.investigation_failed).toBe("调查没有完成");
    expect(jaIncidentDetail.timelineKind.investigation_failed).toBeTruthy();
  });
});
