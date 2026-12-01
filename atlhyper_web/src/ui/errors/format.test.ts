import { describe, expect, it } from "vitest";
import { ERROR_STATES, ERROR_STATE_TONE, bucketTimes } from "./format";

describe("错误页的展示映射", () => {
  it("分桶的起点：后端给的起点加 i 个桶宽", () => {
    expect(bucketTimes("2026-12-01T02:00:00Z", 1800, 3)).toEqual(["2026-12-01T02:00:00.000Z", "2026-12-01T02:30:00.000Z", "2026-12-01T03:00:00.000Z"]);
    expect(bucketTimes("2026-12-01T02:00:00Z", 60, 0)).toEqual([]);
  });
  it("每个状态都有颜色", () => {
    for (const s of ERROR_STATES) expect(ERROR_STATE_TONE[s]).toBeDefined();
  });
});
