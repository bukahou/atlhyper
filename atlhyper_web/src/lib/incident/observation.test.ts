import { describe, expect, it } from "vitest";
import { zhIncidentDetail } from "@/i18n/locales/incident-zh";
import { jaIncidentDetail } from "@/i18n/locales/incident-ja";
import { observationText } from "./round";

const now = new Date("2026-12-18T09:00:00Z");

describe("恢复观察中那一句（观察期与预计关闭时刻由后端给）", () => {
  it("写观察期几小时、到什么时刻没再出问题就关闭", () => {
    const text = observationText({ periodSeconds: 48 * 3600, closeAt: "2026-12-20T09:00:00Z" }, zhIncidentDetail, now);
    expect(text).toContain("恢复观察期 48 小时");
    expect(text).toContain("都没再出问题就关闭");
    expect(observationText({ periodSeconds: 6 * 3600, closeAt: "2026-12-18T15:00:00Z" }, jaIncidentDetail, now)).toContain("6 時間");
  });
  it("进入恢复观察的时刻读不到：只写观察期", () => {
    expect(observationText({ periodSeconds: 6 * 3600, closeAt: null }, zhIncidentDetail, now)).toBe("恢复观察期 6 小时：期间没再出问题就关闭");
  });
  it("观察期为 0（计划内的中断）：不写 0 小时，只写等着关闭", () => {
    const zero = { periodSeconds: 0, closeAt: "2026-12-18T09:00:00Z" };
    expect(observationText(zero, zhIncidentDetail, now)).toBe("已确认恢复，下一次检查时关闭");
    expect(observationText({ periodSeconds: 0, closeAt: null }, jaIncidentDetail, now)).toBe("回復を確認済み。次回のチェックでクローズします");
  });
  it("维护时段里已恢复、时段还没结束：写到时段结束的时刻关闭；过了那一刻写下一次检查时", () => {
    const inWindow = { periodSeconds: 0, closeAt: new Date(2026, 11, 18, 19, 20).toISOString() };
    expect(observationText(inWindow, zhIncidentDetail, new Date(2026, 11, 18, 19, 5))).toBe("已确认恢复，到时段结束（12-18 19:20）关闭");
    expect(observationText(inWindow, jaIncidentDetail, new Date(2026, 11, 18, 19, 5))).toContain("12-18 19:20");
    expect(observationText(inWindow, zhIncidentDetail, new Date(2026, 11, 18, 19, 21))).toBe("已确认恢复，下一次检查时关闭");
  });
  it("不在恢复观察中：空串", () => {
    expect(observationText(null, zhIncidentDetail, now)).toBe("");
  });
});
