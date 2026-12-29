import { describe, expect, it } from "vitest";
import { AxiosError, AxiosHeaders } from "axios";
import { accountFailure, passwordProblem, reauthNeeded } from "./account-failure";

const httpError = (status: number, data: object = {}) =>
  new AxiosError("x", "ERR", undefined, undefined, { status, statusText: "", headers: {}, config: { headers: new AxiosHeaders() }, data });

describe("accountFailure", () => {
  it("没有原因代码时按状态码归类；没收到回答单独一种（事情可能已经做成了）", () => {
    expect(accountFailure(httpError(401)).kind).toBe("wrong");
    expect(accountFailure(httpError(429)).kind).toBe("tooMany");
    expect(accountFailure(httpError(400)).kind).toBe("incomplete");
    expect(accountFailure(httpError(500)).kind).toBe("unknown");
    expect(accountFailure(new AxiosError("timeout", "ECONNABORTED")).kind).toBe("noAnswer");
    expect(accountFailure(new Error("x")).kind).toBe("unknown");
  });
  it("锁定规则与剩余时间来自后端；密码不对时不看状态码是 401 还是 403", () => {
    const wrong = { error: "x", code: "bad_credentials", lockThreshold: 10, maxLockMinutes: 55 };
    for (const status of [401, 403]) expect(accountFailure(httpError(status, wrong))).toEqual({ kind: "wrong", params: { attempts: 10, minutes: 55 } });
    expect(accountFailure(httpError(429, { error: "x", code: "account_locked", retryAfterSeconds: 61 }))).toEqual({ kind: "locked", params: { minutes: 2 } });
    expect(accountFailure(httpError(429, { error: "x", code: "source_locked", retryAfterSeconds: 300 }))).toEqual({ kind: "sourceLocked", params: { minutes: 5 } });
    expect(accountFailure(httpError(429, { error: "x", code: "rate_limited", retryAfterSeconds: 5 }))).toEqual({ kind: "busy", params: { seconds: 5, minutes: 1 } });
    expect(accountFailure(httpError(403, { error: "x", code: "account_disabled" })).kind).toBe("disabled");
    expect(accountFailure(httpError(400, { error: "x", code: "setup_code_invalid" })).kind).toBe("linkInvalid");
  });
  it("凭验证码的几种：码不对、寄不了、该凭的换了、邮箱不行，各说各的", () => {
    for (const [status, code, kind] of [
      [400, "mail_code_invalid", "mailCodeInvalid"], [409, "mail_not_configured", "mailNotConfigured"], [409, "password_proof_changed", "proofChanged"],
      [409, "email_taken", "emailTaken"], [409, "email_already_set", "emailAlreadySet"],
    ] as const) expect(accountFailure(httpError(status, { error: "x", code })).kind, code).toBe(kind);
    expect(accountFailure(httpError(400, { error: "x", field: "email", problem: "format" })).kind).toBe("emailInvalid");
    expect(accountFailure(httpError(400, { error: "x", code: "invalid_params", field: "email", problem: "format" })).kind).toBe("emailInvalid");
  });
});

it("新密码不合要求：只认标在 password 上的", () => {
  expect(passwordProblem(httpError(400, { field: "password", problem: "too_short", params: { min: 12 } }))).toEqual({ problem: "too_short", params: { min: 12 } });
  expect(passwordProblem(httpError(400, { field: "username", problem: "format" }))).toBeNull();
});

it("要先确认是本人：带着怎么确认；权限不够的 403 不是它", () => {
  expect(reauthNeeded(httpError(403, { error: "x", code: "reauth_required", method: "external", provider: "google" }))).toMatchObject({ method: "external", provider: "google" });
  expect(reauthNeeded(httpError(403, { error: "x" }))).toBeNull();
  expect(reauthNeeded(new Error("x"))).toBeNull();
});
