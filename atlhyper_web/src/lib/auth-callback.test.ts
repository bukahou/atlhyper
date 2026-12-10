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

  it("失败：已知原因码原样返回，未知一律 application", () => {
    expect(parseAuthCallbackFragment("#error=disabled")).toEqual({ kind: "error", reason: "disabled" });
    expect(parseAuthCallbackFragment("#error=%3Cscript%3E")).toEqual({ kind: "error", reason: "application" });
  });

  it("既无 ok 也无 error（含旧的 token=…）→ application", () => {
    expect(parseAuthCallbackFragment("")).toEqual({ kind: "error", reason: "application" });
    expect(parseAuthCallbackFragment("#token=abc.def")).toEqual({ kind: "error", reason: "application" });
  });
});
