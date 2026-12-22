import { describe, expect, it } from "vitest";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import { freshConclusionSkipText } from "./fresh-conclusion-skip";

describe("时间线「沿用上一份结论」", () => {
  const skip = { trigger: "state_escalated" as const, confidencePct: 90, lastTokens: 66000 };
  it("哪一种触发、沿用哪一份、把握、那一次用了多少 token 都写出来", () => {
    expect(freshConclusionSkipText(skip, "12:03", zhIncidentDetail)).toBe(
      "升级时没有再自动做深度分析：沿用 12:03 那份结论（把握 90%），那之后没有新的信号种类、新的受影响对象和新的变更；可以手动深入调查（那一次用了 66K token）",
    );
  });
  it("没记下用了多少时不写那半句；日文同样填满", () => {
    expect(freshConclusionSkipText({ ...skip, lastTokens: undefined }, "12:03", zhIncidentDetail)).not.toContain("token");
    const ja = freshConclusionSkipText(skip, "12:03", jaIncidentDetail);
    expect(ja).toContain("昇格");
    expect(ja).toContain("90%");
    expect(ja).not.toContain("{");
  });
});
