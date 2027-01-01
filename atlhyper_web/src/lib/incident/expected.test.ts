import { describe, expect, it } from "vitest";
import { expectedJa } from "@/i18n/locales/ui-expected-ja";
import { expectedZh } from "@/i18n/locales/ui-expected-zh";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import type { Incident } from "@/api/aiops";
import type { components } from "@/types/api.gen";
import type { IncidentTimelineItem } from "@/types/incident-view";
import { isPlanned } from "@/lib/incident/format";
import { expectedCause, expectedNotice, expectedTimelineText, incidentTones, last7dNoteText } from "./expected";

type Expected = components["schemas"]["IncidentExpected"];
const rollout: Expected = { kind: "rollout", label: "checkout", until: "2026-01-05T03:10:00Z", labelHidden: false, windowId: null, overdueAt: null };
const maintenance: Expected = { kind: "window", label: "每周重启", until: "2026-01-05T22:20:00Z", labelHidden: false, windowId: null, overdueAt: null };
const turned: Expected = { ...rollout, overdueAt: "2026-01-05T03:12:00Z" };
const at = (iso: string) => iso.slice(11, 16);
const now = new Date("2026-01-05T22:10:00Z");
const overdueItem = (reason: components["schemas"]["ExpectedOverdueDetail"]["reason"]): Pick<IncidentTimelineItem, "kind" | "expected"> => ({ kind: "expected_overdue", expected: { kind: "rollout", label: "checkout", reason } });
const incident = (state: Incident["state"], expected: Expected | null, timelineView: Pick<IncidentTimelineItem, "kind" | "expected">[] = [], closeReason: "" | "recovered" | "stale" = "") => ({ state, expected, timelineView, closeReason, clearing: null });
const clearing = { since: "2026-01-05T03:09:00Z", confirmAt: "2026-01-05T03:19:00Z", remainingSeconds: 600 };

describe("isPlanned", () => {
  it("后端给了 expected 且没转过才算；旧版主控不给这个字段时不算", () => {
    expect(isPlanned({ expected: rollout })).toBe(true);
    expect(isPlanned({ expected: turned })).toBe(false);
    expect(isPlanned({ expected: null })).toBe(false);
    expect(isPlanned({})).toBe(false);
  });
});

describe("expectedCause", () => {
  it("发布写工作负载名，维护时段写时段名；没有名字时只写哪一种", () => {
    expect(expectedCause(rollout, expectedZh)).toBe("发布 checkout");
    expect(expectedCause(maintenance, expectedZh)).toBe("维护时段「每周重启」");
    expect(expectedCause({ kind: "window", label: "" }, expectedZh)).toBe("维护时段");
    expect(expectedCause(rollout, expectedJa)).toBe("checkout のリリース");
  });
});

describe("expectedNotice（事件页顶上那一条）", () => {
  it("还没恢复：为什么算计划内、到什么时候还没恢复就转成正常故障", () => {
    const n = expectedNotice(incident("incident", rollout), expectedZh, at, now);
    expect(n?.text).toBe("计划内的中断：正在发布 checkout。这种发布先停旧的再起新的，中间一定会断。");
    expect(n?.rule).toBe("不通知、不自动调查。到 03:10 还没恢复，就转成正常故障，照常通知和调查。");
    expect(expectedNotice(incident("warning", maintenance), expectedZh, at, now)?.text).toBe("计划内的中断：现在是维护时段「每周重启」，这段时间出的问题是预期内的。");
    expect(expectedNotice(incident("incident", rollout), expectedJa, at, now)?.rule).toContain("03:10");
  });
  it("已回落、正在确认：不写正在发布、不写到什么时候（截止时刻可能已过），写确认后关闭", () => {
    const n = expectedNotice({ ...incident("incident", rollout), clearing }, expectedZh, at, now);
    expect(n?.text).toBe("计划内的中断：发布 checkout 时先停旧的再起新的，中间一定会断。已经回落，正在确认。");
    expect(n?.rule).toBe("不通知、不自动调查。确认恢复后就关闭；确认之前又断、又不在计划内的，转成正常故障。");
    expect(expectedNotice({ ...incident("incident", maintenance), clearing }, expectedZh, at, now)?.text).toBe("计划内的中断：出在维护时段「每周重启」里。已经回落，正在确认。");
    expect(expectedNotice({ ...incident("incident", rollout), clearing }, expectedJa, at, now)?.rule).not.toContain("03:10");
    expect(expectedNotice({ ...incident("incident", turned, [overdueItem("still_down")]), clearing }, expectedZh, at, now)?.text).toContain("转成正常故障");
  });
  it("维护时段里已回落、正在确认：时段还没结束时写到什么时候关闭；已经结束的写确认后关闭", () => {
    const rule = (when: string) => expectedNotice({ ...incident("incident", maintenance), clearing }, expectedZh, at, new Date(when))?.rule;
    expect(rule("2026-01-05T22:10:00Z")).toBe("不通知、不自动调查。确认恢复后，到时段结束（22:20）关闭。");
    expect(rule("2026-01-05T22:20:00Z")).toBe("不通知、不自动调查。确认恢复后就关闭；确认之前又断、又不在计划内的，转成正常故障。");
    expect(expectedNotice({ ...incident("incident", maintenance), clearing }, expectedJa, at, now)?.rule).toContain("22:20");
    const releasing = expectedNotice({ ...incident("incident", rollout), clearing }, expectedZh, at, new Date("2026-01-05T03:00:00Z"));
    expect(releasing?.rule).toContain("确认恢复后就关闭"); // 发布的截止时刻还没到也不写到什么时候：确认恢复就关
  });
  it("恢复了：不再写到什么时候；因失联关闭的不说已经恢复", () => {
    const n = expectedNotice(incident("stable", rollout, [], "recovered"), expectedZh, at, now);
    expect(n?.text).toBe("计划内的中断：发布 checkout 时先停旧的再起新的，中间一定会断。已经恢复。");
    expect(n?.rule).not.toContain("03:10");
    expect(expectedNotice(incident("recovery", maintenance), expectedZh, at, now)?.text).toBe("计划内的中断：出在维护时段「每周重启」里。已经恢复。");
    const lost = expectedNotice(incident("stable", rollout, [], "stale"), expectedZh, at, now);
    expect(lost?.text).toContain("不知道有没有恢复");
    expect(lost?.text).not.toContain("已经恢复");
  });
  it("转成过正常故障：写什么时候转的、为什么；原因读不到时不写原因", () => {
    const text = (items: Pick<IncidentTimelineItem, "kind" | "expected">[]) => expectedNotice(incident("incident", turned, items), expectedZh, at, now)?.text;
    expect(text([{ kind: "created" }, overdueItem("still_down")])).toBe("原来按计划内的中断算（发布 checkout），03:12 转成正常故障：发布完成后还没恢复。");
    expect(text([overdueItem("other_signal")])).toContain("同一个对象又出了别的问题");
    expect(text([])).toBe("原来按计划内的中断算（发布 checkout），03:12 转成正常故障。");
  });
  it("不是计划内开的、旧版主控没给：不出", () => {
    expect(expectedNotice(incident("incident", null), expectedZh, at, now)).toBeNull();
    expect(expectedNotice({ state: "incident", closeReason: "", clearing: null, timelineView: [] }, expectedZh, at, now)).toBeNull();
  });
});

describe("expectedTimelineText", () => {
  it("转成正常故障那一条写原来算哪一种、为什么转；中日文每个原因都有", () => {
    expect(expectedTimelineText(overdueItem("rollout_failed"), false, expectedZh)).toBe("计划内的中断转成正常故障（发布 checkout）：发布失败");
    expect(expectedTimelineText(overdueItem("deadline"), false, expectedJa)).toBe("計画内の中断を通常の障害に切り替え（checkout のリリース）：リリースの期限を過ぎても完了していない");
    expect(expectedTimelineText(overdueItem("new_reason" as never), false, expectedZh)).toBe("计划内的中断转成正常故障（发布 checkout）");
    for (const reason of Object.keys(expectedZh.overdueReason)) expect(expectedJa.overdueReason[reason]).toBeTruthy();
  });
  it("计划内的恢复与关闭不提观察期；转过的、别的条目照平时的写", () => {
    expect(expectedTimelineText({ kind: "recovery_started" }, true, expectedZh)).toBe("确认恢复");
    expect(expectedTimelineText({ kind: "closed" }, true, expectedZh)).toContain("不另外观察");
    expect(expectedTimelineText({ kind: "closed" }, false, expectedZh)).toBeNull();
    expect(expectedTimelineText({ kind: "created" }, true, expectedZh)).toBeNull();
  });
});

describe("incidentTones", () => {
  it("计划内的一律灰；转成正常故障后与别的事件一样", () => {
    expect(incidentTones({ state: "incident", severity: "critical", expected: rollout })).toEqual({ severity: "", strong: false, state: "", hot: false });
    expect(incidentTones({ state: "incident", severity: "critical", clearing: {}, expected: rollout }).state).toBe("");
    expect(incidentTones({ state: "incident", severity: "critical", expected: turned })).toEqual({ severity: "crit", strong: true, state: "crit", hot: true });
  });
  it("对照：正常故障照旧（已回落的黄、恢复了的灰）", () => {
    expect(incidentTones({ state: "warning", severity: "medium", clearing: {}, expected: null })).toEqual({ severity: "warn", strong: false, state: "warn", hot: true });
    expect(incidentTones({ state: "stable", severity: "high" })).toEqual({ severity: "crit", strong: false, state: "", hot: false });
  });
});

describe("last7dNoteText", () => {
  const data = { severeFrom: "critical", last7dSevere: 2, expectedLast7d: 3 };
  it("有计划内的才写不含几起（个数是后端给的）", () => {
    const copy = { severe: incidentsZh.stats.severe, severity: incidentsZh.severity };
    expect(last7dNoteText(data, copy, expectedZh)).toBe("严重及以上 2 起 · 不含计划内的 3 起");
    expect(last7dNoteText({ ...data, expectedLast7d: 0 }, copy, expectedZh)).toBe("严重及以上 2 起");
  });
});
