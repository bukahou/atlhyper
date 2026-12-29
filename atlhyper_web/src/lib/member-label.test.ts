import { describe, expect, it } from "vitest";
import { memberLabel } from "./member-label";

const row = { name: "#12", username: "", displayName: "", email: "" };

describe("名单上怎么称呼一个人", () => {
  it.each([
    ["用外部账号登录的，去掉后面带的哪一家", { ...row, name: "Alice (google)", displayName: "Alice", email: "alice@example.com", upstream: "google" }, "Alice", false],
    ["名字自己带括号的不动", { ...row, name: "Alice (ops)", displayName: "Alice (ops)", email: "alice@example.com" }, "Alice (ops)", false],
    ["只有账号名", { ...row, name: "admin", username: "admin" }, "admin", false],
    ["加进来还没注册、没填名字的写邮箱", { ...row, email: "zhao@example.com" }, "zhao@example.com", true],
    ["用外部账号登录、没有名字的也写邮箱", { ...row, name: "#12 (google)", email: "zhao@example.com", upstream: "google" }, "zhao@example.com", true],
    ["什么都没有的写编号", row, "#12", false],
  ])("%s", (_label, member, name, titledByEmail) => {
    expect(memberLabel(member)).toEqual({ name, titledByEmail });
  });
});
