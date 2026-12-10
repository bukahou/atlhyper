import { describe, expect, it } from "vitest";
import { AxiosError, AxiosHeaders } from "axios";
import { loginFailure } from "./login-failure";

const httpError = (status: number, data: object = {}) =>
  new AxiosError("x", "ERR", undefined, undefined, { status, statusText: "", headers: {}, config: { headers: new AxiosHeaders() }, data });

describe("loginFailure", () => {
  it("没有原因代码时按状态码归类", () => {
    expect(loginFailure(httpError(401)).kind).toBe("wrong");
    expect(loginFailure(httpError(403)).kind).toBe("disabled");
    expect(loginFailure(httpError(429)).kind).toBe("tooMany");
    expect(loginFailure(httpError(400)).kind).toBe("incomplete");
    expect(loginFailure(httpError(500)).kind).toBe("unknown");
    expect(loginFailure(new Error("network")).kind).toBe("unknown");
  });
  it("锁定规则与剩余时间来自后端", () => {
    expect(loginFailure(httpError(401, { error: "x", code: "bad_credentials", maxAttempts: 5, lockMinutes: 15 }))).toEqual({ kind: "wrong", params: { attempts: 5, minutes: 15 } });
    expect(loginFailure(httpError(429, { error: "x", code: "account_locked", retryAfterSeconds: 61 }))).toEqual({ kind: "locked", params: { minutes: 2 } });
  });
});
