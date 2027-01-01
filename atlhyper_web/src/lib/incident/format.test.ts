import { describe, expect, it } from "vitest";
import { activeDurationText, delayLabel, durationLabel, incidentStateText, isActive } from "./format";

const u = { s: "{n} 秒", m: "{n} 分钟", h: "{h} 小时 {m} 分钟", hOnly: "{h} 小时", d: "{d} 天 {h} 小时", dOnly: "{d} 天" };

describe("durationLabel", () => {
  it("整点、整天不写 0 分钟、0 小时", () => {
    expect(durationLabel(3600, u)).toBe("1 小时");
    expect(durationLabel(4 * 3600 + 30, u)).toBe("4 小时");
    expect(durationLabel(2 * 86400, u)).toBe("2 天");
    expect(durationLabel(3 * 3600 + 60, u)).toBe("3 小时 1 分钟");
  });

  it("分钟数进位到 60 时写 1 小时", () => {
    expect(durationLabel(3569, u)).toBe("59 分钟");
    expect(durationLabel(3570, u)).toBe("1 小时");
    expect(durationLabel(3599, u)).toBe("1 小时");
  });

  it("按大小换单位", () => {
    expect(durationLabel(42, u)).toBe("42 秒");
    expect(durationLabel(540, u)).toBe("9 分钟");
    expect(durationLabel(3 * 3600 + 25 * 60, u)).toBe("3 小时 25 分钟");
    expect(durationLabel(2 * 86400 + 5 * 3600, u)).toBe("2 天 5 小时");
  });
});

describe("isActive", () => {
  it("警告与事件中算进行中，恢复观察与已恢复不算", () => {
    expect(isActive("warning")).toBe(true);
    expect(isActive("incident")).toBe(true);
    expect(isActive("recovery")).toBe(false);
    expect(isActive("stable")).toBe(false);
  });
});

describe("delayLabel", () => {
  const d = { s: "{n} 秒", ms: "{m} 分 {s} 秒", m: "{m} 分钟", h: "{h} 小时 {m} 分钟", hOnly: "{h} 小时" };
  it("一小时内精确到秒", () => {
    expect(delayLabel(0, d)).toBe("0 秒");
    expect(delayLabel(20, d)).toBe("20 秒");
    expect(delayLabel(90, d)).toBe("1 分 30 秒");
    expect(delayLabel(120, d)).toBe("2 分钟");
    expect(delayLabel(3900, d)).toBe("1 小时 5 分钟");
    expect(delayLabel(7200, d)).toBe("2 小时");
  });
});

describe("activeDurationText", () => {
  it("复发过：各段相加的时长，写明几段", () => {
    expect(activeDurationText({ activeSeconds: (3 * 60 + 23) * 60, episodes: 4 }, u, "（{n} 段相加）", "不知道何时结束")).toBe("3 小时 23 分钟（4 段相加）");
  });
  it("只有一段：只写时长", () => {
    expect(activeDurationText({ activeSeconds: 580, episodes: 1 }, u, "（{n} 段相加）", "不知道何时结束")).toBe("10 分钟");
  });
  it("失联关闭（后端给 endUnknown）：写不知道何时结束，不写数", () => {
    expect(activeDurationText({ activeSeconds: 0, episodes: 3, endUnknown: true }, u, "（{n} 段相加）", "不知道何时结束")).toBe("不知道何时结束");
    expect(activeDurationText({ activeSeconds: 600, episodes: 1, endUnknown: false }, u, "（{n} 段相加）", "不知道何时结束")).toBe("10 分钟");
  });
});

describe("incidentStateText", () => {
  const shown = (x: { state: string; closeReason?: string; expected?: { overdueAt: string | null } }, copy: Parameters<typeof incidentStateText>[1]) =>
    incidentStateText({ closeReason: "", expected: null, ...x }, copy, "当作新的平时");
  const copy = { state: { incident: "进行中", stable: "已恢复" } as Record<string, string>, stateLost: "失联关闭" };
  it("因失联关闭的写失联关闭，不写已恢复", () => {
    expect(shown({ state: "stable", closeReason: "stale" }, copy)).toBe("失联关闭");
    expect(shown({ state: "stable", closeReason: "new_usual" }, copy)).toBe("当作新的平时");
  });
  it("计划内的中断没有观察期：确认恢复后等关闭的那一会儿写已恢复；转成正常故障的照旧写恢复观察中", () => {
    const c = { state: { recovery: "恢复观察中", stable: "已恢复", incident: "进行中" } as Record<string, string>, stateLost: "失联关闭" };
    expect(shown({ state: "recovery", expected: { overdueAt: null } }, c)).toBe("已恢复");
    expect(shown({ state: "incident", expected: { overdueAt: null } }, c)).toBe("进行中");
    expect(shown({ state: "recovery", expected: { overdueAt: "2026-01-05T03:12:00Z" } }, c)).toBe("恢复观察中");
    expect(shown({ state: "recovery" }, c)).toBe("恢复观察中");
  });
  it("对照：观察期满关闭的、关闭原因没记下的、进行中的照旧", () => {
    expect(shown({ state: "stable", closeReason: "recovered" }, copy)).toBe("已恢复");
    expect(shown({ state: "stable", closeReason: "" }, copy)).toBe("已恢复");
    expect(shown({ state: "incident" }, copy)).toBe("进行中");
    expect(shown({ state: "odd" }, copy)).toBe("odd");
  });
});
