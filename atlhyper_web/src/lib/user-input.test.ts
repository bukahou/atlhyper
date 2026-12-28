import { describe, expect, it } from "vitest";
import { AxiosError, AxiosHeaders } from "axios";
import { newUserBody, newUserProblems, userWriteFailure } from "./user-input";

const draft = { username: " ops ", displayName: "", email: "", role: 1 };
const httpError = (status: number, code: string) =>
  new AxiosError("x", "ERR", undefined, undefined, { status, statusText: "", headers: {}, config: { headers: new AxiosHeaders() }, data: { code } });

describe("用户输入", () => {
  it("账号必填；邮箱选填，填了要合规", () => {
    expect(newUserProblems({ ...draft, username: " " })).toEqual(["usernameRequired"]);
    expect(newUserProblems({ ...draft, email: "not-mail" })).toEqual(["emailInvalid"]);
    expect(newUserProblems({ ...draft, email: "a@example.com" })).toEqual([]);
  });
  it("请求体：账号去空格、选填的空着不传，没有密码", () => {
    expect(newUserBody(draft)).toEqual({ username: "ops", role: 1 });
    expect(newUserBody({ ...draft, displayName: " 小王 ", email: "a@example.com" })).toMatchObject({ displayName: "小王", email: "a@example.com" });
  });
  it("失败看原因代码；不认识的 400 当输入不合规", () => {
    expect(userWriteFailure(httpError(409, "username_taken"))).toBe("usernameTaken");
    expect(userWriteFailure(httpError(409, "last_admin"))).toBe("lastAdmin");
    expect(userWriteFailure(httpError(409, "member_protected"))).toBe("protected");
    expect(userWriteFailure(httpError(503, "setup_codes_kept"))).toBe("codesKept");
    expect(userWriteFailure(httpError(503, "programs_kept"))).toBe("programsKept");
    expect(userWriteFailure(httpError(404, "not_found"))).toBe("notFound");
    expect(userWriteFailure(httpError(400, "invalid_params"))).toBe("invalidInput");
    expect(userWriteFailure(httpError(500, "internal"))).toBe("unknown");
    expect(userWriteFailure(new Error("x"))).toBe("unknown");
  });
});
