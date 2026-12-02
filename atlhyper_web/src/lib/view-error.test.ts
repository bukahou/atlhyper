import { describe, expect, it } from "vitest";
import { viewErrorCode } from "./view-error";

const err = (code: unknown) => ({ response: { data: { code } } });

describe("viewErrorCode", () => {
  it("只认规格里的代码", () => {
    expect(viewErrorCode(err("no_snapshot"))).toBe("no_snapshot");
    expect(viewErrorCode(err("whatever"))).toBeNull();
    expect(viewErrorCode(new Error("x"))).toBeNull();
    expect(viewErrorCode(null)).toBeNull();
  });
});
