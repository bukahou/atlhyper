import { describe, expect, it } from "vitest";
import { incidentPageJa } from "@/i18n/locales/ui-incident-page-ja";
import { incidentPageZh } from "@/i18n/locales/ui-incident-page-zh";
import { type IncidentMoment, investigationStateOf, mainKind, momentRows } from "./page";

const now = new Date("2026-12-20T12:00:00Z");
const planned = { kind: "rollout" as const, label: "checkout", labelHidden: false, windowId: null, until: "2026-12-20T03:02:00Z", overdueAt: null };

describe("主卡是哪一种", () => {
  it.each([
    ["查清了", { expected: null, investigationState: "found" }, true, "found"],
    ["只查清了直接原因", { expected: null, investigationState: "partial" }, true, "partial"],
    ["没查清", { expected: null, investigationState: "unclear" }, true, "unclear"],
    ["正在查", { expected: null, investigationState: "running" }, true, "running"],
    ["没查过", { expected: null, investigationState: "none" }, true, "none"],
    ["没有权限的访客：查清了也不说原因", { expected: null, investigationState: "found" }, false, "locked"],
    ["计划内（发布）：访客也看得到为什么断", { expected: planned, investigationState: "none" }, false, "planned"],
    ["计划内（维护时段）", { expected: { ...planned, kind: "window" }, investigationState: "none" }, true, "planned"],
    ["计划内但有人让它查过：看结论", { expected: planned, investigationState: "found" }, true, "found"],
    ["转成了正常故障：不再按计划内", { expected: { ...planned, overdueAt: "2026-12-20T03:03:00Z" }, investigationState: "none" }, true, "none"],
  ] as const)("%s", (_, x, can, want) => {
    expect(mainKind(x as Parameters<typeof mainKind>[0], x.investigationState, can)).toBe(want);
  });

  it("查到哪一步以调查结果为准：手动开始调查后不等详情刷新就换成正在查、查清了", () => {
    expect(investigationStateOf(undefined, "none")).toBe("none");
    expect(investigationStateOf(undefined, undefined)).toBe("none");
    expect(investigationStateOf({ status: "running", conclusion: "" }, "none")).toBe("running");
    expect(investigationStateOf({ status: "done", conclusion: "unclear" }, "none")).toBe("unclear");
    expect(investigationStateOf({ status: "done", conclusion: "partial" }, "found")).toBe("partial");
    for (const w of [incidentPageZh, incidentPageJa]) for (const s of ["none", "running", "failed", "found", "partial", "unclear"] as const) expect(w.locked.title[s], s).toBeTruthy();
    expect(investigationStateOf({ status: "failed", conclusion: "" }, "found")).toBe("failed");
  });
});

const moment = (kind: IncidentMoment["kind"], at: string, more: Partial<IncidentMoment> = {}): IncidentMoment => ({ kind, at, notAfter: false, ref: "", url: "", ...more });

describe("来龙去脉", () => {
  it("提交带短号与页面；只知道不晚于的照实写", () => {
    const rows = momentRows([moment("changed", "2026-12-18T03:00:00Z", { ref: "2222222", url: "https://github.com/example-org/example-repo/commit/2222222" }), moment("live", "2026-12-18T03:08:00Z", { notAfter: true }), moment("started", "2026-12-20T03:00:00Z")], false, incidentPageZh.moments, now);
    expect(rows.map((r) => r.label)).toEqual(["写这几行的提交", "随发布上线", "开始出问题"]);
    expect(rows[0].ref).toBe("2222222");
    expect(rows[1].time.startsWith("不晚于 ")).toBe(true);
    expect(rows.map((r) => r.tone)).toEqual(["", "warn", "crit"]);
  });
  it("计划内的说断开与恢复，不说出问题", () => {
    const list = [moment("release", "2026-12-20T03:00:00Z"), moment("started", "2026-12-20T03:01:00Z"), moment("recovered", "2026-12-20T03:02:00Z")];
    expect(momentRows(list, true, incidentPageZh.moments, now).map((r) => r.label)).toEqual(["开始发布", "断开", "恢复"]);
    expect(momentRows(list, true, incidentPageJa.moments, now).map((r) => r.label)).toEqual(["リリース開始", "中断", "復旧"]);
  });
  it("复发过的写又出问题；只有一个时刻不画", () => {
    expect(momentRows([moment("started", "2026-12-20T03:00:00Z"), moment("reopened", "2026-12-20T04:00:00Z")], false, incidentPageZh.moments, now)[1].label).toBe("又出问题");
    expect(momentRows([moment("started", "2026-12-20T03:00:00Z")], false, incidentPageZh.moments, now)).toEqual([]);
    expect(momentRows(undefined, false, incidentPageZh.moments, now)).toEqual([]);
  });
});
