import { describe, expect, it } from "vitest";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { quickRecoverySkipText } from "./quick-recovery-skip";

describe("时间线「很快自己恢复，没做深度分析」", () => {
  it("等了多久、累计异常、门槛都按后端给的秒数写", () => {
    const skip = { waitSeconds: 120, limitSeconds: 300, activeSeconds: 30 };
    expect(quickRecoverySkipText(skip, zhIncidentDetail, incidentsZh.duration)).toBe(
      "没有自动做深度分析：开立后等了 2 分钟，那时风险已回落、累计异常 30 秒，不到 5 分钟（很快自己恢复）；摘要照常，可以手动深入调查",
    );
    const ja = quickRecoverySkipText(skip, jaIncidentDetail, incidentsJa.duration);
    expect(ja).toContain("30 秒");
    expect(ja).not.toContain("{");
  });
});
