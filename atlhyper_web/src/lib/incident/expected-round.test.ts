import { describe, expect, it } from "vitest";
import { expectedJa } from "@/i18n/locales/ui-expected-ja";
import { expectedZh } from "@/i18n/locales/ui-expected-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import type { components } from "@/types/api.gen";
import { expectedRoundText } from "./expected-round";

type Round = components["schemas"]["ExpectedRound"];
const reboot: Round["expected"] = { kind: "window", label: "每周重启路由器", windowId: 7, labelHidden: false, until: "2026-01-05T22:20:00Z", overdueAt: null };
const rollout: Round["expected"] = { ...reboot, kind: "rollout", label: "checkout", windowId: null };
const none = { ongoing: 0, clearing: 0, recovered: 0, lost: 0, overdue: 0 };
const text = (x: Partial<Round>, zh = true) =>
  expectedRoundText(
    { expected: reboot, startedAt: "07:01", total: 1, ...none, shortestSeconds: 60, longestSeconds: 180, ...x },
    zh ? expectedZh : expectedJa,
    zh ? incidentsZh.duration : incidentsJa.duration,
    (iso) => iso,
  );

describe("expectedRoundText（列表上方那条的最近一次）", () => {
  it("一次断网带出 22 起：写带出几起、每起断了多久，不只写其中一起", () => {
    expect(text({ total: 22, recovered: 22 })).toBe("最近一次：维护时段「每周重启路由器」，07:01 开始，带出 22 起，每起断了 1 分钟到 3 分钟，都已恢复");
    expect(text({ total: 22, recovered: 22, longestSeconds: 60 })).toContain("每起断了 1 分钟，都已恢复");
    const ja = text({ total: 22, recovered: 22 }, false);
    expect(ja).toContain("22 件");
    expect(ja).toContain("1 分〜3 分");
  });
  it("还有断着的：写几起还断着，不写断了多久", () => {
    expect(text({ total: 22, ongoing: 5, clearing: 17 })).toBe("正在断：维护时段「每周重启路由器」，07:01 开始，带出 22 起，5 起还断着");
  });
  it("各起不一样时分开写；转成了正常故障的一定写出来", () => {
    expect(text({ total: 22, clearing: 3, recovered: 17, lost: 1, overdue: 1 })).toBe(
      "最近一次：维护时段「每周重启路由器」，07:01 开始，带出 22 起，每起断了 1 分钟到 3 分钟，17 起已恢复，3 起已经回落、正在确认，1 起失联关闭、不知道有没有恢复，1 起转成了正常故障",
    );
    expect(text({ total: 3, ongoing: 1, recovered: 1, overdue: 1 })).toContain("1 起还断着，1 起转成了正常故障");
    expect(text({ total: 2, lost: 1, overdue: 1, shortestSeconds: null, longestSeconds: null })).not.toMatch(/断了|分钟/);
  });
  it("只有一起：写它断了多久、现在怎样", () => {
    expect(text({ expected: rollout, recovered: 1, shortestSeconds: 30, longestSeconds: 30 })).toBe("最近一次：发布 checkout，07:01 起断了 30 秒，已恢复");
    expect(text({ expected: rollout, ongoing: 1, shortestSeconds: null, longestSeconds: null })).toBe("正在断：发布 checkout，07:01 开始");
    expect(text({ expected: rollout, clearing: 1, shortestSeconds: 30, longestSeconds: 30 })).toBe("最近一次：发布 checkout，07:01 起断了 30 秒，已经回落，正在确认");
    expect(text({ expected: rollout, lost: 1, shortestSeconds: null, longestSeconds: null })).toBe("最近一次：发布 checkout，07:01 开始，失联关闭，不知道有没有恢复");
    expect(text({ expected: rollout, recovered: 1, shortestSeconds: 30, longestSeconds: 30 }, false)).toContain("checkout のリリース、07:01 から 30 秒");
  });
  it("看的人拿不到时段名：只写维护时段", () => {
    expect(text({ expected: { ...reboot, label: "", labelHidden: true, windowId: null }, total: 22, recovered: 22 })).toContain("最近一次：维护时段，07:01 开始，带出 22 起");
  });
});
