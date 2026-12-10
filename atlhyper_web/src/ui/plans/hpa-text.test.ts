import { describe, expect, it } from "vitest";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { hpaLead } from "./hpa-text";

describe("hpaLead", () => {
  const hpa = { name: "checkout", minReplicas: 2, maxReplicas: 8, currentReplicas: 3, desiredReplicas: 3 };
  it("调副本数而对象归 HPA 管：写明哪个 HPA、上下限与现在几个，说清不执行、去哪里改", () => {
    expect(hpaLead(hpa, incidentsZh.plans.hpa)).toBe("这个对象归 HPA checkout 管（2–8 个，现在 3 个）：调的副本数会被 HPA 按指标改回，所以不执行。要改请去调 HPA 的最少 / 最多副本数。");
    expect(hpaLead(hpa, incidentsJa.plans.hpa)).toContain("HPA checkout");
  });
});
