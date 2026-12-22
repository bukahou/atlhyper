import { describe, expect, it } from "vitest";
import { zhIncidentDetail as d } from "@/i18n/locales/incident-zh";
import { recoveryText } from "./recovery";

const now = new Date(2026, 11, 22, 18, 0);
const at = (h: number, m: number) => new Date(2026, 11, 22, h, m).toISOString();

describe("页头的服务恢复", () => {
  it("拿到了：写时刻", () => {
    expect(recoveryText({ at: at(12, 4), basis: "pod_ready", unknownReason: "", riskFellAt: at(12, 6) }, "Pod", d, now)).toBe("服务恢复：12-22 12:04");
  });
  it("服务这类没有就绪状态：不写未知，改说风险回落的时刻与原因", () => {
    const text = recoveryText({ at: null, basis: "", unknownReason: "no_ready_state", riskFellAt: at(12, 6) }, "服务", d, now);
    expect(text).toMatch(/^风险回落：12-22 12:06（.*服务没有就绪状态/);
    expect(text).not.toContain("未知");
  });
  it("有就绪状态但没看到重新就绪：同样给风险回落的时刻，原因不同", () => {
    expect(recoveryText({ at: null, basis: "", unknownReason: "not_observed", riskFellAt: at(12, 6) }, "Deployment", d, now)).toMatch(/^风险回落：12-22 12:06（.*没看到它重新就绪/);
  });
  it("失联关闭：照实写不知道", () => {
    expect(recoveryText({ at: null, basis: "", unknownReason: "lost", riskFellAt: null }, "服务", d, now)).toBe("服务恢复：不知道（失联期间没有数据）");
  });
});
