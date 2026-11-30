import { describe, expect, it } from "vitest";
import { AxiosError, AxiosHeaders } from "axios";
import { newUserBody, newUserProblems, userWriteFailure } from "./user-input";

const draft = { username: " ops ", password: " p ", displayName: "", email: "", role: 1 };
const httpError = (status: number) =>
  new AxiosError("x", "ERR", undefined, undefined, { status, statusText: "", headers: {}, config: { headers: new AxiosHeaders() }, data: {} });

describe("用户输入", () => {
  it("账号与密码必填；邮箱选填，填了要合规", () => {
    expect(newUserProblems({ ...draft, username: " ", password: "" })).toEqual(["usernameRequired", "passwordRequired"]);
    expect(newUserProblems({ ...draft, email: "not-mail" })).toEqual(["emailInvalid"]);
    expect(newUserProblems({ ...draft, email: "a@example.com" })).toEqual([]);
  });
  it("请求体：账号去空格、密码原样、选填的空着不传", () => {
    expect(newUserBody(draft)).toEqual({ username: "ops", password: " p ", role: 1 });
    expect(newUserBody({ ...draft, displayName: " 小王 ", email: "a@example.com" })).toMatchObject({ displayName: "小王", email: "a@example.com" });
  });
  it("失败按状态码归类", () => {
    expect(userWriteFailure(httpError(409))).toBe("conflict");
    expect(userWriteFailure(httpError(404))).toBe("notFound");
    expect(userWriteFailure(httpError(400))).toBe("invalidInput");
    expect(userWriteFailure(httpError(500))).toBe("unknown");
    expect(userWriteFailure(new Error("x"))).toBe("unknown");
  });
});
