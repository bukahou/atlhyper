import { describe, expect, it } from "vitest";
import { retryAfterSeconds, viewErrorCode } from "./view-error";

const err = (code: unknown) => ({ response: { data: { code } } });

describe("viewErrorCode", () => {
  it("只认规格里的代码", () => {
    expect(viewErrorCode(err("no_snapshot"))).toBe("no_snapshot");
    expect(viewErrorCode(err("whatever"))).toBeNull();
    expect(viewErrorCode(new Error("x"))).toBeNull();
    expect(viewErrorCode(null)).toBeNull();
  });
});

describe("retryAfterSeconds", () => {
  const withHeader = (v: unknown) => ({ response: { status: 429, headers: { "retry-after": v } } });
  it("读 429 带的 Retry-After 秒数", () => {
    expect(retryAfterSeconds(withHeader("12"))).toBe(12);
    expect(retryAfterSeconds(withHeader(5))).toBe(5);
  });
  it("没带、读不出或不是正数时为 null", () => {
    expect(retryAfterSeconds(withHeader(undefined))).toBeNull();
    expect(retryAfterSeconds(withHeader("soon"))).toBeNull();
    expect(retryAfterSeconds(withHeader("0"))).toBeNull();
    expect(retryAfterSeconds(new Error("network"))).toBeNull();
    expect(retryAfterSeconds(null)).toBeNull();
  });
});
