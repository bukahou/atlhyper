import { describe, expect, it } from "vitest";
import { backendUrl } from "./backend";

describe("backendUrl", () => {
  it("设了就用它", () => expect(backendUrl("http://atlhyper-controller:8080", true)).toBe("http://atlhyper-controller:8080"));
  it("正式构建没设、写错：报错，不猜一个", () => {
    for (const value of [undefined, "", "  ", "atlhyper-controller:8080", "/api"]) expect(() => backendUrl(value, true), String(value)).toThrow("API_URL");
  });
  it("开发时没设用本机默认值，写错照样报错", () => {
    expect(backendUrl(undefined, false)).toBe("http://localhost:8080");
    expect(() => backendUrl("localhost", false)).toThrow("API_URL");
  });
});
