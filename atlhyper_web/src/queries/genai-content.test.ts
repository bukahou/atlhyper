import { describe, expect, it, vi } from "vitest";

vi.mock("@/api/genai", () => ({ getGenAICallContent: vi.fn() }));

import { genaiContentQuery } from "./genai";

describe("genaiContentQuery", () => {
  it("收起后不留缓存：再次查看会重新向后端要（每次查看都记审计）", () => {
    const options = genaiContentQuery("c1", "t1", "s1", "svc", true);
    expect(options.gcTime).toBe(0);
    expect(options.refetchOnWindowFocus).toBe(false);
    expect(options.enabled).toBe(true);
  });
  it("没点「显示」不取", () => {
    expect(genaiContentQuery("c1", "t1", "s1", "svc", false).enabled).toBe(false);
  });
});
