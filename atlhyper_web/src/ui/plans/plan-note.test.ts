import { describe, expect, it } from "vitest";
import type { ActionPlan } from "@/api/plans";
import { incidentPlansEn } from "@/i18n/locales/ui-incident-plans-en";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { PLAN_IRREVERSIBLE_REASONS, PLAN_STEP_CODES, afterRollbackText, confirmRevertText, planNote, verificationText } from "./plan-note";

const now = new Date("2026-12-04T03:00:00Z");
const plan = (over: Partial<ActionPlan>): ActionPlan =>
  ({ status: "proposed", expiresAt: "", steps: [{ at: "2026-12-01T00:00:00Z", status: "proposed", actor: "alice", commandId: "", code: "", unmet: [], note: "", takenOver: null }], ...over }) as ActionPlan;

describe("planNote", () => {
  it("不挂事件、待批准的方案写出到期时刻", () => {
    const at = "2026-12-08T05:00:00Z";
    const got = planNote(plan({ expiresAt: at }), incidentsZh.plans, now);
    expect(got).toContain("前没人批准");
    expect(got).not.toContain("{time}");
  });

  it("作废的方案按原因说：事件关了 / 过了期限", () => {
    const expired = (code: "incident_closed" | "not_approved_in_time") =>
      plan({ status: "expired", steps: [{ at: "2026-12-08T05:00:00Z", status: "expired", actor: "atlhyper", commandId: "", code, unmet: [], note: "", takenOver: null }] });
    expect(planNote(expired("incident_closed"), incidentsZh.plans, now)).toContain("事件已经关闭");
    expect(planNote(expired("not_approved_in_time"), incidentsZh.plans, now)).toContain("没人批准");
  });

  it("三件事的每一种都有中日文；没有执行回执的说法里不写执行成功", () => {
    for (const s of [incidentsZh.plans, incidentsJa.plans]) {
      for (const group of [s.facts.labels, s.facts.execution, s.facts.criteria, s.facts.recovery]) {
        for (const [code, text] of Object.entries(group)) expect(text, code).toBeTruthy();
      }
    }
    expect(incidentsZh.plans.facts.execution.confirmed).toContain("回报执行成功");
    expect(incidentsZh.plans.facts.execution.current_value).toContain("没有执行回执");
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

describe("confirmRevertText", () => {
  it("能改回去时说会改回；改不回去时按后端给的原因说", () => {
    const s = incidentsZh.plans;
    expect(confirmRevertText(plan({ reversible: true, irreversibleReason: "" }), s)).toBe(s.confirmRevert);
    expect(confirmRevertText(plan({ reversible: false, irreversibleReason: "unset_before" }), s)).toContain("原来没设");
    expect(confirmRevertText(plan({ reversible: false, irreversibleReason: "restart" }), s)).toContain("重启");
    // 批准时再核对一次：还找不到就不执行，方案留在待批准（不再说「没达标只会记下失败」）
    const missing = confirmRevertText(plan({ reversible: false, irreversibleReason: "target_missing" }), s);
    expect(missing).toContain("找不到");
    expect(missing).toContain("不执行");
    expect(missing).not.toContain("没达标");
    const missingJa = confirmRevertText(plan({ reversible: false, irreversibleReason: "target_missing" }), incidentsJa.plans);
    expect(missingJa).toContain("実行しません");
    expect(missingJa).not.toContain("未達");
    expect(confirmRevertText(plan({ reversible: false, irreversibleReason: "" }), s)).toBe(s.confirmNoRevert);
  });

  it("这一类这一轮没采到、核对不了时说照样执行、不会自动改回，不说找不到就不执行", () => {
    const zh = confirmRevertText(plan({ reversible: false, irreversibleReason: "target_unverified" }), incidentsZh.plans);
    expect(zh).toContain("核对不了");
    expect(zh).toContain("照样执行");
    expect(zh).toContain("不会自动改回");
    expect(zh).not.toContain("不执行");
    const ja = confirmRevertText(plan({ reversible: false, irreversibleReason: "target_unverified" }), incidentsJa.plans);
    expect(ja).toContain("確認できません");
    expect(ja).toContain("そのまま実行");
    expect(ja).not.toContain("実行しません");
  });

  it("规格里改不回去的每一种原因都有中日文", () => {
    for (const reason of PLAN_IRREVERSIBLE_REASONS) {
      expect(incidentsZh.plans.irreversible[reason], reason).toBeTruthy();
      expect(incidentsJa.plans.irreversible[reason], reason).toBeTruthy();
    }
  });
});

describe("批准被拦下的原因", () => {
  it("批准接口回 409 的原因代码都有中日文", () => {
    for (const code of ["plan_state", "plan_expired", "plan_superseded", "plan_incident_recovered", "plan_incident_changed", "plan_command_taken", "target_busy", "argo_managed", "hpa_managed", "target_missing", "target_replaced"]) {
      expect(incidentsZh.plans.errors[code], code).toBeTruthy();
      expect(incidentsJa.plans.errors[code], code).toBeTruthy();
    }
  });
  it("没下发、记失败暂时写不进库（503 plan_result_pending）：中日文都说集群没有改动、不会再下发", () => {
    expect(incidentsZh.plans.errors.plan_result_pending).toContain("集群没有改动");
    expect(incidentsZh.plans.errors.plan_result_pending).toContain("不会再下发");
    expect(incidentsJa.plans.errors.plan_result_pending).toContain("クラスターは変更されていません");
  });
});

describe("afterRollbackText", () => {
  const back = (afterRollback: ActionPlan["afterRollback"], code: ActionPlan["steps"][number]["code"], unmet: ActionPlan["steps"][number]["unmet"] = []) =>
    plan({ status: "rolled_back", confirmedBy: "", afterRollback, steps: [{ at: "2026-12-08T05:00:00Z", status: "rolled_back", actor: "atlhyper", commandId: "", code, unmet, note: "", takenOver: null }] });
  const slow = { metric: "service.p99_ms" as const, entityKey: "shop/service/checkout", service: "checkout", op: "lte" as const, value: 260, actual: 900, samples: 500, outcome: "not_met" as const };

  it("还在盯 / 恢复了 / 还没恢复（写清哪个服务）/ 没法判（写原因），中日文都有；这几步的代码不再当成方案的说明", () => {
    for (const s of [incidentsZh.plans, incidentsJa.plans]) {
      expect(afterRollbackText(back("watching", "rollout_done"), s)?.tone).toBe("mut2");
      expect(afterRollbackText(back("recovered", "rollback_recovered"), s)?.tone).toBe("ok");
      const bad = afterRollbackText(back("not_recovered", "rollback_not_recovered", [slow]), s);
      expect(bad?.tone).toBe("crit");
      expect(bad?.text).toContain("checkout");
      for (const code of ["no_data", "target_replaced", "target_missing", "controller_behind", "pods_rebuilt", "too_few_requests", "changed_elsewhere"] as const) {
        const got = afterRollbackText(back("unjudged", code), s);
        expect(got?.text, code).toContain(s.afterRollback.why[code]);
        expect(got?.text, code).not.toMatch(/[{}]/);
        expect(planNote(back("unjudged", code), s, now), code).toBe("");
      }
    }
    expect(afterRollbackText(back("", ""), incidentsZh.plans)).toBeNull();
  });
});

describe("verificationText", () => {
  it("写最近一次核实：谁、生效了没有、看到了什么；结论仍按下结论的那一步写", () => {
    const at = "2026-12-08T05:00:00Z";
    const step = (code: ActionPlan["steps"][number]["code"], actor: string, note = "") => ({ at, status: "failed", actor, commandId: "", code, unmet: [], note, takenOver: null });
    const s = incidentsZh.plans;
    const p = plan({ status: "failed", confirmedBy: "", steps: [step("result_unverified", "atlhyper"), step("verified_not_effective", "bob", "still 512Mi")] });
    const text = verificationText(p, s, now);
    expect(text).toContain("bob");
    expect(text).toContain(s.verify.outcome.not_effective);
    expect(text).toContain("still 512Mi");
    expect(planNote(p, s, now)).toBe(s.codes.result_unverified);
    expect(verificationText(plan({ status: "failed", steps: [step("result_unverified", "atlhyper")] }), s, now)).toBe("");
  });
});

describe("被别处接管而停下", () => {
  it("写明是谁、什么时候；不知道时刻的不留空位；中日文每一种都有", () => {
    const step = (takenOver: ActionPlan["steps"][number]["takenOver"]) => ({ at: "2026-12-08T05:00:00Z", status: "failed", actor: "atlhyper", commandId: "", code: "changed_elsewhere" as const, unmet: [], note: "", takenOver });
    const text = (s: typeof incidentsZh.plans, by: ActionPlan["steps"][number]["takenOver"]) => planNote(plan({ status: "failed", confirmedBy: "", steps: [step(by)] }), s, now);
    const edited = text(incidentsZh.plans, { kind: "writer", by: "kubectl-edit", at: "2026-12-03T02:00:00Z" });
    expect(edited).toContain(incidentsZh.plans.codes.changed_elsewhere);
    expect(edited).toContain("kubectl-edit");
    for (const s of [incidentsZh.plans, incidentsJa.plans]) {
      for (const kind of ["writer", "command", "replaced", "hpa", "argo", "argo_unknown"] as const) {
        const got = text(s, { kind, by: "x", at: "" });
        expect(got).not.toMatch(/[{}]/);
        expect(got.length).toBeGreaterThan(s.codes.changed_elsewhere.length);
      }
    }
  });
});

describe("待核实的说明", () => {
  it("只说不知道执行了没有，不说达标没有：没法判的也会待核实，达标没有由结论那一步说", () => {
    expect(incidentsZh.plans.needsVerification.result_unknown).not.toContain("达标");
    expect(incidentsJa.plans.needsVerification.result_unknown).not.toMatch(/目標|未達/);
  });
});

describe("没有自动执行的原因", () => {
  it("名额给了另一条、那一条没执行成时也写这一句：不说已经执行过或用掉", () => {
    expect(incidentsZh.plans.held.quota_used).not.toContain("用掉");
    expect(incidentsJa.plans.held.quota_used).not.toContain("使い切");
  });

  it("后端给的每一种三种语言都有", () => {
    for (const s of [incidentsZh.plans, incidentsJa.plans, incidentPlansEn]) {
      for (const code of ["quota_used", "before_recovery", "hpa_managed", "argo_managed", "target_busy", "target_missing", "target_replaced", "superseded", "expired", "plan_state", "error", "system_namespace", "scale_to_zero", "unrelated_target"]) {
        expect(s.held[code], code).toBeTruthy();
      }
    }
  });
});
