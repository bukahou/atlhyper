import { describe, expect, it } from "vitest";
import { autonomyFailureKey } from "./autonomy-failure";

const withCode = (code: string) => ({ response: { status: 400, data: { code } } });

describe("autonomyFailureKey", () => {
  it("按后端的原因代码选句子", () => {
    expect(autonomyFailureKey(withCode("analysis_not_configured"))).toBe("noAnalysisModel");
    expect(autonomyFailureKey(withCode("invalid_params"))).toBe("invalid");
    expect(autonomyFailureKey(withCode("internal"))).toBe("failed");
    expect(autonomyFailureKey(new Error("x"))).toBe("failed");
  });
});
