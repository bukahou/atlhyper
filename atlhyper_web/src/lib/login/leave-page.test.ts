import { afterEach, describe, expect, it, vi } from "vitest";
import { leaveTo } from "./leave-page";

afterEach(() => vi.unstubAllGlobals());

describe("送去外部程序给的地址", () => {
  it("只去 http 与 https 的绝对地址", () => {
    const location = { href: "https://atlhyper.example.com/connect" };
    vi.stubGlobal("window", { location });
    for (const bad of ["javascript:alert(1)", "data:text/html,x", "/relative", "", "claude://callback"]) expect(leaveTo(bad), bad).toBe(false);
    expect(location.href).toBe("https://atlhyper.example.com/connect");
    for (const good of ["https://client.example.com/callback?code=x&state=y", "http://localhost:53682/callback?code=x"]) {
      expect(leaveTo(good)).toBe(true);
      expect(location.href).toBe(good);
    }
  });
});
