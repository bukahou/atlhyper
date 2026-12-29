import { describe, expect, it } from "vitest";
import { memberLabel } from "./member-label";

const row = { name: "#12", email: "" };

describe("名单上怎么称呼一个人", () => {
  it.each([
    ["用外部账号登录的，去掉后面带的哪一家", { ...row, name: "Alice (google)", email: "alice@example.com", upstream: "google" }, "Alice", false],
    ["名字自己带括号的不动", { ...row, name: "Alice (ops)", email: "alice@example.com" }, "Alice (ops)", false],
    ["只有账号名", { ...row, name: "admin" }, "admin", false],
    ["没有名字的，后端给的就是邮箱", { ...row, name: "zhao@example.com", email: "zhao@example.com" }, "zhao@example.com", true],
    ["用外部账号登录、没有名字的也写邮箱", { ...row, name: "zhao@example.com (google)", email: "zhao@example.com", upstream: "google" }, "zhao@example.com", true],
    ["什么都没有的写编号", row, "#12", false],
  ])("%s", (_label, member, name, titledByEmail) => {
    expect(memberLabel(member)).toEqual({ name, titledByEmail });
  });
});
