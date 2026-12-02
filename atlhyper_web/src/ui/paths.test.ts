import { describe, expect, it } from "vitest";
import { isInternalPath, paths, safeReturnPath } from "./paths";

describe("safeReturnPath", () => {
  it("站内地址原样回去", () => {
    expect(safeReturnPath("/settings/notify?tab=rule")).toBe("/settings/notify?tab=rule");
    expect(safeReturnPath("/")).toBe("/");
  });
  it("站外、协议相对、登录页本身与空值都回总览", () => {
    for (const raw of ["https://example.com/x", "//example.com", "/\\\\example.com", "/login", "/login?next=/", "", null, undefined]) {
      expect(safeReturnPath(raw)).toBe(paths.home());
    }
  });
  it("夹着控制字符的地址回总览（浏览器解析前会删掉制表符与换行，\"/\\t/evil\" 就成了 \"//evil\"）", () => {
    for (const raw of ["/\t/example.com", "/\n/example.com", "/\r/example.com", "/x\u0000y", "/x\u007f", "/a\\b"]) {
      expect(safeReturnPath(raw)).toBe(paths.home());
    }
    // 地址参数里的 %09 由 URLSearchParams 解成制表符后到这里
    expect(safeReturnPath(new URLSearchParams("next=/%09/example.com").get("next"))).toBe(paths.home());
  });
  it("登录地址带上要回去的地方", () => {
    expect(paths.login("/settings/ai")).toBe("/login?next=%2Fsettings%2Fai");
  });
});

describe("isInternalPath", () => {
  it("只有以 / 开头的本站地址算站内", () => {
    expect(isInternalPath("/services")).toBe(true);
    for (const raw of ["https://github.com/x", "//example.com", "/\\\\example.com", "mailto:a@example.com", "", "/\t/example.com", "/\n/example.com"]) {
      expect(isInternalPath(raw)).toBe(false);
    }
  });
});
