import { describe, expect, it } from "vitest";
import { ERROR_STATES, ERROR_STATE_TONE, bucketTimes, errorAskDraft } from "./format";

describe("错误页的展示映射", () => {
  it("分桶的起点：后端给的起点加 i 个桶宽", () => {
    expect(bucketTimes("2026-12-01T02:00:00Z", 1800, 3)).toEqual(["2026-12-01T02:00:00.000Z", "2026-12-01T02:30:00.000Z", "2026-12-01T03:00:00.000Z"]);
    expect(bucketTimes("2026-12-01T02:00:00Z", 60, 0)).toEqual([]);
  });
  it("每个状态都有颜色", () => {
    for (const s of ERROR_STATES) expect(ERROR_STATE_TONE[s]).toBeDefined();
  });
});

describe("错误详情「问 AtlHyper」带上这个错误", () => {
  it("问题里有服务、类型与接口；没有类型时用「未标类型」", () => {
    const tpl = "{service} 的「{type}」错误（{operation}）是怎么回事？";
    expect(errorAskDraft({ service: "checkout", type: "TimeoutError", operation: "POST /pay" }, tpl, "未标类型")).toBe("checkout 的「TimeoutError」错误（POST /pay）是怎么回事？");
    expect(errorAskDraft({ service: "checkout", type: "", operation: "POST /pay" }, tpl, "未标类型")).toBe("checkout 的「未标类型」错误（POST /pay）是怎么回事？");
  });
});
