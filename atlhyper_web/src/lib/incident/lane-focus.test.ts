import { describe, expect, it } from "vitest";
import { laneFocus } from "./lane-focus";

const base = { traceFocus: "latency", errorGroup: "", otherErrorGroups: null, errorsReason: "", slowRequests: true } as const;

describe("laneFocus 服务一环画什么", () => {
  it("时延异常：只画最慢的请求", () => {
    expect(laneFocus(base)).toEqual({ errorGroup: null, otherErrors: null, failedRequests: null, slowRequests: true });
  });

  it("认出了错误：画那一种，不画最慢的请求；还有几种与没读到分开", () => {
    const x = { ...base, traceFocus: "error_group", errorGroup: "0123456789abcdef", otherErrorGroups: 2, slowRequests: false } as const;
    expect(laneFocus(x)).toEqual({ errorGroup: "0123456789abcdef", otherErrors: 2, failedRequests: null, slowRequests: false });
    expect(laneFocus({ ...x, otherErrorGroups: null }).otherErrors).toBeNull();
    expect(laneFocus({ ...x, otherErrorGroups: 0 }).otherErrors).toBe(0);
  });

  it("错误率与时延都异常：错误与最慢的请求都画", () => {
    const got = laneFocus({ ...base, traceFocus: "error_group", errorGroup: "0123456789abcdef", otherErrorGroups: 0 });
    expect([got.errorGroup, got.slowRequests]).toEqual(["0123456789abcdef", true]);
  });

  it("一种都没认出来：画失败的请求并写原因，不退回最慢的请求", () => {
    for (const reason of ["none", "unavailable", "beyond_retention"] as const) {
      expect(laneFocus({ ...base, traceFocus: "failed_requests", errorsReason: reason, slowRequests: false })).toEqual({
        errorGroup: null,
        otherErrors: null,
        failedRequests: reason,
        slowRequests: false,
      });
    }
    expect(laneFocus({ ...base, traceFocus: "failed_requests" }).failedRequests).toBe("unavailable");
  });

  it("不是服务一环：都不画", () => {
    expect(laneFocus({ ...base, traceFocus: "", slowRequests: false })).toEqual({ errorGroup: null, otherErrors: null, failedRequests: null, slowRequests: false });
  });
});
