import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import type { IncidentInvestigation } from "@/api/aiops";
import type { IncidentTimelineItem } from "@/types/incident-view";
import { failedTimelineText, investigationFailureReason, lastFailureLines, rejectedPointLines } from "./investigation-failure";

type Failure = Pick<IncidentInvestigation, "errorCode" | "reportRejections" | "rejectedParts" | "rejectedAt">;
const byCode = (code?: string) => `code:${code ?? "none"}`;

describe("investigationFailureReason", () => {
  it("交了报告但都被退回：写退回了几次、最后一次哪几栏不合格（按错误码判，不看文案）", () => {
    const x: Failure = { errorCode: "ai_report_rejected", reportRejections: 6, rejectedParts: ["change", "confirmed"], rejectedAt: "steps" };
    expect(investigationFailureReason(x, incidentsZh.investigation, byCode)).toBe(
      "交的报告被退回了 6 次，最后一次不合格的是：改动（建议里能直接执行的那一项）、证实了。每次交了什么、为什么被退回，见下面的调查过程",
    );
    expect(investigationFailureReason(x, incidentsJa.investigation, byCode)).toContain("6 回");
  });
  it("被退回的各处在哪里看得到由后端给（rejectedAt）：各步不在时指向下面列出的各处，都没有时不指向下面", () => {
    const x: Failure = { errorCode: "ai_report_rejected", reportRejections: 3, rejectedParts: ["rootCause"], rejectedAt: "rejections" };
    expect(investigationFailureReason(x, incidentsZh.investigation, byCode)).toBe("交的报告被退回了 3 次，最后一次不合格的是：根本原因。每一处为什么被退回，见下面");
    expect(investigationFailureReason({ ...x, rejectedAt: "" }, incidentsZh.investigation, byCode)).toBe("交的报告被退回了 3 次，最后一次不合格的是：根本原因");
    expect(investigationFailureReason({ ...x, rejectedParts: [], rejectedAt: "" }, incidentsZh.investigation, byCode)).toBe("交的报告被退回了 3 次");
    expect(investigationFailureReason({ ...x, rejectedParts: [], rejectedAt: "steps" }, incidentsZh.investigation, byCode)).toBe(
      "交的报告被退回了 3 次。每次交了什么、为什么被退回，见下面的调查过程",
    );
    const ja = investigationFailureReason({ ...x, rejectedAt: "" }, incidentsJa.investigation, byCode);
    expect(ja).toContain("3 回");
    expect(ja).not.toContain("下の");
    expect(investigationFailureReason(x, incidentsJa.investigation, byCode)).toContain("下の");
  });
  it("真的没交（没调交报告的工具）与别的失败：照旧按错误码", () => {
    const noReport: Failure = { errorCode: "ai_no_report", reportRejections: 0, rejectedParts: [], rejectedAt: "" };
    const other: Failure = { errorCode: "", reportRejections: 0, rejectedParts: [], rejectedAt: "" };
    expect(investigationFailureReason(noReport, incidentsZh.investigation, byCode)).toBe("code:ai_no_report");
    expect(investigationFailureReason(other, incidentsZh.investigation, byCode)).toBe("code:none");
  });
  it("每一栏都有中日文叫法", () => {
    const all: Failure["rejectedParts"] = ["summary", "directCause", "rootCause", "causeGap", "confirmed", "ruledOut", "open", "confidence", "proposals", "change", "structure"];
    for (const part of all) {
      expect(incidentsZh.investigation.parts[part]).toBeTruthy();
      expect(incidentsJa.investigation.parts[part]).toBeTruthy();
    }
  });
});

describe("lastFailureLines", () => {
  type Last = NonNullable<IncidentInvestigation["lastFailure"]>;
  const base: Last = { errorCode: "ai_budget_exhausted", startedAt: "2026-12-07T15:30:00Z", requestedBy: "bob", note: "看一下 DNS", reportRejections: 0, rejectedParts: [], rejections: [] };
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
  const base: Failure = { role: "analysis", trigger: "manual", auto: false, errorCode: "ai_budget_exhausted", startedAt: "2026-12-08T09:00:00Z", reportRejections: 0, rejectedParts: [], rejections: [] };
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
  it("报告都被退回的：原因写退回了几次、哪几栏（不指向下面）", () => {
    const rejected: Failure = { ...base, errorCode: "ai_report_rejected", reportRejections: 2, rejectedParts: ["change"] };
    expect(failedTimelineText(rejected, "bob", zhIncidentDetail.timelineInvestigationFailed, byCode, "有人", incidentsZh.investigation)).toBe(
      "bob 发起的调查没有完成：交的报告被退回了 2 次，最后一次不合格的是：改动（建议里能直接执行的那一项）",
    );
  });
  it("时间线的种类有中日文叫法", () => {
    expect(zhIncidentDetail.timelineKind.investigation_failed).toBe("调查没有完成");
    expect(jaIncidentDetail.timelineKind.investigation_failed).toBeTruthy();
  });
});

describe("rejectedPointLines", () => {
  type Point = IncidentInvestigation["rejections"][number];
  const p = (round: number, field: string, detail: string): Point => ({ round, field, section: "change", category: "invalid_value", detail });
  it("每一处写第几轮、位置与原因；只知道最后一次的写「最后一次」；原因不给时写栏名", () => {
    expect(rejectedPointLines([p(2, "proposals[0].change.image", "写成 shop/web:latest")], incidentsZh.investigation)).toEqual([
      { label: "第 2 轮 · proposals[0].change.image", detail: "写成 shop/web:latest" },
    ]);
    expect(rejectedPointLines([p(0, "", "")], incidentsZh.investigation)).toEqual([{ label: "最后一次交", detail: "改动（建议里能直接执行的那一项）" }]);
    expect(rejectedPointLines([p(3, "summary", "x")], incidentsJa.investigation)[0].label).toContain("summary");
  });
});
