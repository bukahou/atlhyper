import { describe, expect, it } from "vitest";
import { incidentPageJa } from "@/i18n/locales/ui-incident-page-ja";
import { incidentPageZh } from "@/i18n/locales/ui-incident-page-zh";
import { leadText, type InvestigationLead } from "./cause";

const lead = (x: Partial<InvestigationLead>): InvestigationLead => ({ kind: "root", statement: "上限太小", confidence: 0.8, gap: "", ...x });

describe("只放得下一句时的原因", () => {
  it("写明是根本原因还是直接原因；都没查清时写最可能的，说不出就写还差什么", () => {
    const zh = incidentPageZh.cause.lead;
    expect(leadText(lead({}), zh)).toBe("根本原因：上限太小");
    expect(leadText(lead({ kind: "direct", statement: "内存超限被终止", gap: "差曲线" }), zh)).toBe("直接原因：内存超限被终止（根本原因还不确定）");
    expect(leadText(lead({ kind: "unclear", statement: "存储慢", gap: "差曲线" }), zh)).toBe("没查清，最可能：存储慢");
    expect(leadText(lead({ kind: "unclear", statement: "", gap: "差曲线" }), zh)).toBe("没查清，还差：差曲线");
  });
  it("日文每一种都带得出那一句", () => {
    const ja = incidentPageJa.cause.lead;
    for (const kind of ["root", "direct", "unclear"] as const) expect(leadText(lead({ kind }), ja)).toContain("上限太小");
    expect(leadText(lead({ kind: "unclear", statement: "", gap: "差曲线" }), ja)).toContain("差曲线");
  });
});
