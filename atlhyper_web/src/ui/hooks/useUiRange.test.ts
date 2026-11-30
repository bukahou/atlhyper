import { describe, expect, it } from "vitest";
import { parseUiRange } from "./useUiRange";

describe("parseUiRange", () => {
  it("预设原样；自定义拆成起止；读不懂的落到 1 小时", () => {
    expect(parseUiRange("24h")).toEqual({ kind: "preset", preset: "24h" });
    expect(parseUiRange("custom:2026-11-30T04:32:00Z~2026-11-30T05:32:00Z")).toEqual({ kind: "custom", from: "2026-11-30T04:32:00Z", to: "2026-11-30T05:32:00Z" });
    expect(parseUiRange("custom:yesterday~now")).toEqual({ kind: "preset", preset: "1h" });
    expect(parseUiRange("90d")).toEqual({ kind: "preset", preset: "1h" });
  });
});
