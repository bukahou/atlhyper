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
  it("登录地址带上要回去的地方", () => {
    expect(paths.login("/settings/ai")).toBe("/login?next=%2Fsettings%2Fai");
  });
});

describe("isInternalPath", () => {
  it("只有以 / 开头的本站地址算站内", () => {
    expect(isInternalPath("/services")).toBe(true);
    for (const raw of ["https://github.com/x", "//example.com", "/\\\\example.com", "mailto:a@example.com", ""]) {
      expect(isInternalPath(raw)).toBe(false);
    }
  });
});
