import { describe, it, expect } from "vitest";
import { aiCodeMessage, aiKnownCodeMessage } from "./ai-error";

const texts = {
  analysisFailed: "generic", errorRoleUnassigned: "role", errorBudgetExhausted: "budget", errorConfig: "config",
  errorAuth: "auth", errorRateLimited: "rate", errorUnreachable: "unreachable", errorInterrupted: "cut",
  errorRefused: "refused", errorUpstream: "upstream", errorBadRequest: "bad_request", errorTimeout: "timeout", analysisInterrupted: "interrupted",
  errorNoReport: "no-report", errorReportRejected: "rejected", errorCooldown: "cooldown", errorBackgroundBusy: "busy",
  errorOutputTruncated: "truncated", errorInputBudget: "input-budget",
};

describe("aiCodeMessage", () => {
  it("深度分析状态的错误码", () => {
    expect(aiCodeMessage("analysis_interrupted", texts)).toBe("interrupted");
    expect(aiCodeMessage("ai_role_unassigned", texts)).toBe("role");
  });
});

describe("aiKnownCodeMessage", () => {
  it.each([
    ["ai_config", "config"],
    ["ai_auth", "auth"],
    ["ai_rate_limited", "rate"],
    ["ai_unreachable", "unreachable"],
    ["ai_interrupted", "cut"],
    ["ai_refused", "refused"],
    ["ai_bad_request", "bad_request"],
    ["ai_no_report", "no-report"],
    ["ai_report_rejected", "rejected"],
    ["ai_cooldown", "cooldown"],
    ["ai_background_busy", "busy"],
    ["ai_output_truncated", "truncated"],
    ["ai_input_budget", "input-budget"],
  ])("%s → %s", (code, want) => {
    expect(aiKnownCodeMessage(code, texts)).toBe(want);
  });
  it("认不得的码返回 undefined，由调用方兜底", () => {
    expect(aiKnownCodeMessage("weird", texts)).toBeUndefined();
    expect(aiKnownCodeMessage(undefined, texts)).toBeUndefined();
    expect(aiKnownCodeMessage("toString", texts)).toBeUndefined();
  });
});
