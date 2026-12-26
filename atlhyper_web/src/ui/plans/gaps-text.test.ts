import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { gapsList, planGapsNote, timelineGapsText } from "./gaps-text";

const zh = incidentsZh.plans.gaps;
const ja = incidentsJa.plans.gaps;

describe("方案缺项的说法", () => {
  it("按码取说法，核对不了的另标，没见过的码原样", () => {
    const gaps = [
      { need: "fresh_data" as const, unverified: false },
      { need: "evidence" as const, unverified: true },
    ];
    expect(gapsList(gaps, zh)).toBe("目标数据是新的、调查有依据（有证实的判断、把握不低）（核对不了）");
    expect(gapsList([{ need: "authorized", unverified: false }], ja)).toBe("「自動で対処」レベルと許可リストに含まれている");
    expect(gapsList([{ need: "x" as never, unverified: false }], zh)).toBe("x");
  });
  it("待批准写现在缺的；批准过的写批准时缺的；都齐、没记为空", () => {
    const gap = [{ need: "incident_open" as const, unverified: false }];
    expect(planGapsNote({ gaps: gap, approvalGaps: null }, zh)).toContain("自动执行要的几项现在缺：事件仍需处理");
    expect(planGapsNote({ gaps: [], approvalGaps: gap }, zh)).toBe("批准时缺：事件仍需处理（照常执行）");
    expect(planGapsNote({ gaps: [], approvalGaps: [] }, zh)).toBe("");
    expect(planGapsNote({ gaps: [], approvalGaps: null }, zh)).toBe("");
  });
  it("时间线：没有自动执行写「缺」，批准写「批准时缺」", () => {
    const gap = [{ need: "latest_report" as const, unverified: false }];
    expect(timelineGapsText("plan_auto_held", gap, zh)).toBe("缺：调查是最新的，留在待批准");
    expect(timelineGapsText("plan_approved", gap, ja)).toBe("承認時に不足：調査が最新（通常どおり実行）");
    expect(timelineGapsText("plan_approved", [], zh)).toBe("");
  });
  it("旧版 Agent 所在集群的缺项有中日文", () => {
    expect(gapsList([{ need: "sequenced_agent", unverified: false }], zh)).toContain("序号");
    expect(gapsList([{ need: "sequenced_agent", unverified: false }], ja)).toContain("連番");
  });
  it("改的对象不带 UID（只能按创建时间核对）的缺项有中日文", () => {
    expect(gapsList([{ need: "target_uid", unverified: false }], zh)).toContain("创建时间");
    expect(gapsList([{ need: "target_uid", unverified: false }], ja)).toContain("作成時刻");
  });
});
