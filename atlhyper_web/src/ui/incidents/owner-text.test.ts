import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { planTimelineText, recoveredText } from "./owner-text";

const owner = {
  none: "没人认领",
  selfRecovered: "自己恢复的（没人认领）",
  lostClosed: "没人认领，因失联关闭（不知道有没有恢复）",
  notNeeded: "不需要认领（计划内的中断）",
  planRecovered: "按方案恢复：{names} 批准了 {n} 份方案",
  planRecoveredHidden: "按方案恢复：{n} 份方案达标",
  planUnclear: incidentsZh.owner.planUnclear,
  atlhyper: "AtlHyper",
  namesSep: "、",
};
const planCopy = {
  plan_approved: "{actor} 批准了方案：{change} · {object}",
  plan_approved_auto: "AtlHyper 按白名单自己执行了方案：{change} · {object}",
  plan_succeeded: "观察期满，达标，改动保留：{change} · {object}",
  plan_succeeded_capture: "抓到了剖析：{object}",
};
const changes = { set_resources: "改 CPU / 内存", restart: "滚动重启" };
const plan = { id: "p1", change: "set_resources" as const, namespace: "shop-dev", name: "plan-sandbox", code: "", auto: false, gaps: [], takenOver: null, execution: "" as const };

describe("recoveredText", () => {
  it("按方案恢复：写批准的人与份数；AtlHyper 自己执行的也算一个；看不到操作人时只写份数", () => {
    expect(recoveredText("plan_recovered", { plans: 2, approvedBy: ["alice"], auto: false, unclear: 0 }, owner)).toBe("按方案恢复：alice 批准了 2 份方案");
    expect(recoveredText("plan_recovered", { plans: 3, approvedBy: ["alice", "bob"], auto: true, unclear: 0 }, owner)).toBe("按方案恢复：alice、bob、AtlHyper 批准了 3 份方案");
    expect(recoveredText("plan_recovered", { plans: 2, approvedBy: [], auto: false, unclear: 0 }, owner)).toBe("按方案恢复：2 份方案达标");
  });
  it("计划内的中断：不需要认领，不说没人认领", () => {
    expect(recoveredText("not_needed", null, owner)).toBe("不需要认领（计划内的中断）");
    expect(recoveredText("not_needed", null, incidentsZh.owner)).not.toContain("没人认领");
    expect(recoveredText("not_needed", null, incidentsJa.owner)).toBe("担当者は不要です（計画内の中断）");
    expect(recoveredText("unclaimed", null, owner)).toBe("没人认领");
  });
  it("没人认领、因失联关闭的：不说自己恢复的", () => {
    expect(recoveredText("lost_closed", null, owner)).toBe("没人认领，因失联关闭（不知道有没有恢复）");
  });
  it("其余照旧", () => {
    expect(recoveredText("self_recovered", null, owner)).toBe("自己恢复的（没人认领）");
    expect(recoveredText("unclaimed", null, owner)).toBe("没人认领");
    expect(recoveredText(undefined, undefined, owner)).toBe("没人认领");
  });
});

describe("planTimelineText", () => {
  it("按种类套模板；AtlHyper 自己执行的用另一句；没有方案内容时不管", () => {
    expect(planTimelineText({ kind: "plan_approved", actor: "alice", plan }, planCopy, changes, "有人")).toBe("alice 批准了方案：改 CPU / 内存 · shop-dev/plan-sandbox");
    expect(planTimelineText({ kind: "plan_approved", actor: "", plan }, planCopy, changes, "有人")).toBe("有人 批准了方案：改 CPU / 内存 · shop-dev/plan-sandbox");
    expect(planTimelineText({ kind: "plan_approved", plan: { ...plan, change: "restart", auto: true } }, planCopy, changes, "有人")).toBe(
      "AtlHyper 按白名单自己执行了方案：滚动重启 · shop-dev/plan-sandbox",
    );
    expect(planTimelineText({ kind: "plan_succeeded", plan }, planCopy, changes, "有人")).toBe("观察期满，达标，改动保留：改 CPU / 内存 · shop-dev/plan-sandbox");
    expect(planTimelineText({ kind: "claimed", actor: "x" }, planCopy, changes, "有人")).toBeNull();
  });
  it("白名单里的方案没有自动执行：有它自己的一句（中日文都有）", () => {
    expect(incidentsJa.owner.planTimeline.plan_auto_held).toBeTruthy();
    expect(planTimelineText({ kind: "plan_auto_held", plan: { ...plan, change: "restart", namespace: "shop", name: "checkout" } }, incidentsZh.owner.planTimeline, changes, "有人")).toBe(
      "白名单里的方案没有自动执行：滚动重启 · shop/checkout",
    );
  });
});

describe("planTimelineText（抓剖析）", () => {
  it("只读的方案有自己的说法时用它（不写「达标，改动保留」）；没有专门说法的照通用的", () => {
    const capture = { ...plan, change: "capture_profile" as const, namespace: "shop", name: "checkout" };
    expect(planTimelineText({ kind: "plan_succeeded", plan: capture }, planCopy, { capture_profile: "抓协程剖析" }, "有人")).toBe("抓到了剖析：shop/checkout");
    expect(planTimelineText({ kind: "plan_approved", actor: "alice", plan: capture }, planCopy, { capture_profile: "抓协程剖析" }, "有人")).toBe("alice 批准了方案：抓协程剖析 · shop/checkout");
  });
});

describe("有没有执行回执分开写", () => {
  it("时间线：没有回执的不写成执行完成，中日文都是", () => {
    const at = (copy: Record<string, string>, kind: string, execution: "confirmed" | "unknown" | "current_value" | "") => planTimelineText({ kind, plan: { ...plan, execution } }, copy, {}, "x")!;
    for (const copy of [incidentsZh.owner.planTimeline, incidentsJa.owner.planTimeline]) {
      expect(at(copy, "plan_executed", "confirmed")).not.toBe(at(copy, "plan_executed", "unknown"));
      expect(at(copy, "plan_succeeded", "current_value")).not.toBe(at(copy, "plan_succeeded", "confirmed"));
      expect(at(copy, "plan_executed", "")).toBeTruthy();
    }
    expect(at(incidentsZh.owner.planTimeline, "plan_executed", "unknown")).not.toContain("完成");
  });

  it("恢复了、有达标的方案但说不清：不说按方案恢复，也不说自己恢复的", () => {
    const text = recoveredText("plan_unclear", { plans: 1, approvedBy: ["alice"], auto: false, unclear: 1 }, owner);
    expect(text).toContain("说不清");
    expect(text).not.toBe(owner.selfRecovered);
  });
});
