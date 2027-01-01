import { describe, it, expect } from "vitest";
import { parseAuthCallbackFragment } from "./auth-callback";

describe("parseAuthCallbackFragment", () => {
  it("成功：ok=1 与 next（地址里没有令牌：登录建在 Cookie 里，页面随后换访问令牌）", () => {
    expect(parseAuthCallbackFragment("#ok=1&next=%2Fobserve%2Flogs")).toEqual({ kind: "success", next: "/observe/logs" });
  });

  it("没有 next 或 next 不安全 → 回首页", () => {
    expect(parseAuthCallbackFragment("#ok=1")).toEqual({ kind: "success", next: "/" });
    for (const bad of ["//evil.example.com", "/\\evil.example.com", "https://evil.example.com", "javascript:alert(1)", "/\t/evil.example.com"]) {
      const r = parseAuthCallbackFragment(`#ok=1&next=${encodeURIComponent(bad)}`);
      expect(r).toEqual({ kind: "success", next: "/" });
    }
  });

  it("失败：已知原因码原样返回，带着原来要去的页面；未知一律 internal", () => {
    expect(parseAuthCallbackFragment("#error=banned&next=%2Fslo")).toEqual({ kind: "error", reason: "banned", next: "/slo" });
    expect(parseAuthCallbackFragment("#error=cancelled&next=%2F%2Fevil.example.com")).toEqual({ kind: "error", reason: "cancelled", next: "/" });
    for (const unknown of ["%3Cscript%3E", "toString", "constructor", "disabled"]) {
      expect(parseAuthCallbackFragment(`#error=${unknown}`)).toEqual({ kind: "error", reason: "internal", next: "/" });
    }
  });

  it("已经用某一家注册过：带着是哪一家；别的原因、没带、带得不像样的没有", () => {
    expect(parseAuthCallbackFragment("#error=registered_with_external&registeredWith=corp&next=%2Fslo")).toEqual({ kind: "error", reason: "registered_with_external", next: "/slo", registeredWith: "corp" });
    expect(parseAuthCallbackFragment("#error=registered_with_external")).toEqual({ kind: "error", reason: "registered_with_external", next: "/" });
    expect(parseAuthCallbackFragment("#error=not_listed&registeredWith=corp")).toEqual({ kind: "error", reason: "not_listed", next: "/" });
  });

  it("既无 ok 也无 error（含旧的 token=…）→ internal", () => {
    expect(parseAuthCallbackFragment("")).toMatchObject({ kind: "error", reason: "internal" });
    expect(parseAuthCallbackFragment("#token=abc.def")).toMatchObject({ kind: "error", reason: "internal" });
  });
});
