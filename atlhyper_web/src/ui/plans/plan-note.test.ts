import { describe, expect, it } from "vitest";
import type { ActionPlan } from "@/api/plans";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { PLAN_STEP_CODES, planNote } from "./plan-note";

const now = new Date("2026-12-04T03:00:00Z");
const plan = (over: Partial<ActionPlan>): ActionPlan =>
  ({ status: "proposed", expiresAt: "", steps: [{ at: "2026-12-01T00:00:00Z", status: "proposed", actor: "alice", commandId: "", code: "" }], ...over }) as ActionPlan;

describe("planNote", () => {
  it("不挂事件、待批准的方案写出到期时刻", () => {
    const at = "2026-12-08T05:00:00Z";
    const got = planNote(plan({ expiresAt: at }), incidentsZh.plans, now);
    expect(got).toContain("前没人批准");
    expect(got).not.toContain("{time}");
  });

  it("作废的方案按原因说：事件关了 / 过了期限", () => {
    const expired = (code: "incident_closed" | "not_approved_in_time") =>
      plan({ status: "expired", steps: [{ at: "2026-12-08T05:00:00Z", status: "expired", actor: "atlhyper", commandId: "", code }] });
    expect(planNote(expired("incident_closed"), incidentsZh.plans, now)).toContain("事件已经关闭");
    expect(planNote(expired("not_approved_in_time"), incidentsZh.plans, now)).toContain("没人批准");
  });

  it("没有说明时为空", () => {
    expect(planNote(plan({}), incidentsZh.plans, now)).toBe("");
  });

  it("要另写一句的步骤说明代码都有中日文", () => {
    for (const code of PLAN_STEP_CODES) {
      expect(incidentsZh.plans.codes[code], code).toBeTruthy();
      expect(incidentsJa.plans.codes[code], code).toBeTruthy();
    }
  });
});
