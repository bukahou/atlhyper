import { describe, expect, it } from "vitest";
import { paths, safeReturnPath } from "./paths";

describe("safeReturnPath", () => {
  it("新界面里的站内地址原样回去", () => {
    expect(safeReturnPath("/next/settings/notify?tab=rule")).toBe("/next/settings/notify?tab=rule");
    expect(safeReturnPath("/next")).toBe("/next");
  });
  it("站外、协议相对、旧界面、登录页本身与空值都回总览", () => {
    for (const raw of ["https://example.com/x", "//example.com", "/\\\\example.com", "/overview", "/next/login?next=/next", "", null, undefined]) {
      expect(safeReturnPath(raw)).toBe(paths.home());
    }
  });
  it("登录地址带上要回去的地方", () => {
    expect(paths.login("/next/settings/ai")).toBe("/next/login?next=%2Fnext%2Fsettings%2Fai");
  });
});
