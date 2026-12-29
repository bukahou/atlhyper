import { describe, expect, it } from "vitest";
import { AxiosError, AxiosHeaders } from "axios";
import { emailProblem, memberWriteFailure, pastedEmails, sameEmail } from "./member-input";

const httpError = (status: number, code: string, more: object = {}) =>
  new AxiosError("x", "ERR", undefined, undefined, { status, statusText: "", headers: {}, config: { headers: new AxiosHeaders() }, data: { code, ...more } });

describe("贴进来的几个邮箱", () => {
  it.each([
    ["一行一个，空行与两头的空白不算", "zhao@example.com\n\n  wang@example.com \n", ["zhao@example.com", "wang@example.com"]],
    ["用逗号、分号、顿号、空格隔开的也认", "a@example.com, b@example.com；c@example.com、d@example.com e@example.com", ["a@example.com", "b@example.com", "c@example.com", "d@example.com", "e@example.com"]],
    ["从邮件里复制来的「名字 <邮箱>」只取邮箱", "陈一 <chen@example.com>\n\"Lin, Yuan\" <lin@example.com>", ["chen@example.com", "lin@example.com"]],
    ["同一个只算一次，不分大小写", "a@example.com\nA@Example.com", ["a@example.com"]],
    ["不像邮箱的照原样留着：是不是由后端说", "zhao.example.com\na@example.com", ["zhao.example.com", "a@example.com"]],
    ["什么都没有", " \n ", []],
  ])("%s", (_label, text, emails) => {
    expect(pastedEmails(text)).toEqual(emails);
  });
});

it("是不是同一个邮箱：不分大小写，两头的空白不算；没有邮箱的和谁都不一样", () => {
  expect(sameEmail(" Chen@Example.com ", "chen@example.com")).toBe(true);
  expect(sameEmail("chen.new@example.com", "chen@example.com")).toBe(false);
  expect(sameEmail("", "")).toBe(false);
  expect(sameEmail("\u212Aate@example.com", "kate@example.com"), "看着像 K 的另一个字符").toBe(false);
});

describe("成员管理没成的原因", () => {
  it("看原因代码；不认识的 400 当输入不合规", () => {
    expect(memberWriteFailure(httpError(409, "email_taken"))).toBe("emailTaken");
    expect(memberWriteFailure(httpError(409, "last_admin"))).toBe("lastAdmin");
    expect(memberWriteFailure(httpError(409, "member_protected"))).toBe("protected");
    expect(memberWriteFailure(httpError(503, "setup_codes_kept"))).toBe("linksKept");
    expect(memberWriteFailure(httpError(503, "sessions_kept"))).toBe("sessionsKept");
    expect(memberWriteFailure(httpError(503, "programs_kept"))).toBe("programsKept");
    expect(memberWriteFailure(httpError(409, "mail_configured"))).toBe("mailConfigured");
    expect(memberWriteFailure(httpError(404, "not_found"))).toBe("notFound");
    expect(memberWriteFailure(httpError(400, "invalid_params"))).toBe("invalidInput");
    expect(memberWriteFailure(httpError(500, "internal"))).toBe("unknown");
    expect(memberWriteFailure(new Error("x"))).toBe("unknown");
  });

  it("改邮箱时怪那一格的两种：不是邮箱、已经有人用；别的不怪它", () => {
    expect(emailProblem(httpError(400, "invalid_params", { field: "email", problem: "format" }))).toBe("invalid");
    expect(emailProblem(httpError(409, "email_taken"))).toBe("taken");
    expect(emailProblem(httpError(503, "sessions_kept"))).toBeNull();
    expect(emailProblem(null)).toBeNull();
  });
});
