import { describe, expect, it } from "vitest";
import { AxiosError, AxiosHeaders } from "axios";
import { loginFailure } from "./login-failure";

const httpError = (status: number) =>
  new AxiosError("x", "ERR", undefined, undefined, { status, statusText: "", headers: {}, config: { headers: new AxiosHeaders() }, data: {} });

describe("loginFailure", () => {
  it("按状态码归类", () => {
    expect(loginFailure(httpError(401))).toBe("wrong");
    expect(loginFailure(httpError(403))).toBe("disabled");
    expect(loginFailure(httpError(429))).toBe("tooMany");
    expect(loginFailure(httpError(400))).toBe("incomplete");
    expect(loginFailure(httpError(500))).toBe("unknown");
    expect(loginFailure(new Error("network"))).toBe("unknown");
  });
});
