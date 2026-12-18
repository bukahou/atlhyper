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
  it("不在恢复观察中：空串", () => {
    expect(observationText(null, zhIncidentDetail, now)).toBe("");
  });
});
