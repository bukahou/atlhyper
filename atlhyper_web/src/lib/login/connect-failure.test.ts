import { describe, expect, it } from "vitest";
import { connectFailure, failedParam } from "./connect-failure";

const httpError = (status: number, code: string) => Object.assign(new Error(code), { isAxiosError: true, response: { status, data: { error: "x", code } } });

describe("允许页走不下去的原因", () => {
  it.each([
    [410, "connect_expired", "expired"],
    [400, "connect_invalid", "invalid"],
    [503, "connect_program_unavailable", "programUnavailable"],
    [409, "connect_prompt_changed", "stale"],
    [409, "connect_account_changed", "accountChanged"],
    [404, "not_found", "off"],
    [401, "session_expired", "signedOut"],
    [503, "programs_kept", "kept"],
    [503, "internal", "unknown"],
  ])("%i %s → %s", (status, code, want) => expect(connectFailure(httpError(status, code))).toBe(want));

  it("没收到回答", () => expect(connectFailure(Object.assign(new Error("timeout"), { isAxiosError: true }))).toBe("noAnswer"));

  it("授权端点带来的", () => {
    expect([failedParam(null), failedParam("invalid_request"), failedParam("program_unavailable"), failedParam("internal"), failedParam("whatever")]).toEqual([null, "invalid", "programUnavailable", "unknown", "unknown"]);
  });
});
