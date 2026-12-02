import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升
const api = vi.hoisted(() => ({
  triggerAnalysis: vi.fn(),
}));
vi.mock("@/api/aiops", () => api);

import { triggerAnalysisMutation } from "./aiops-ai";
import { aiopsKeys } from "./keys";

beforeEach(() => {
  for (const call of Object.values(api)) call.mockReset();
});

describe("triggerAnalysisMutation", () => {
  it("触发成功即重取这起事件的调查结果", async () => {
    api.triggerAnalysis.mockResolvedValue({ message: "ok", alreadyRunning: false });
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, "invalidateQueries");

    await client.getMutationCache().build(client, triggerAnalysisMutation("inc-1")).execute();

    expect(api.triggerAnalysis).toHaveBeenCalledWith("inc-1");
    expect(invalidate).toHaveBeenCalledWith({ queryKey: aiopsKeys.investigation("inc-1") });
  });

  it("触发失败不重取", async () => {
    api.triggerAnalysis.mockRejectedValue(new Error("forbidden"));
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, "invalidateQueries");

    await expect(client.getMutationCache().build(client, triggerAnalysisMutation("inc-1")).execute()).rejects.toThrow("forbidden");
    expect(invalidate).not.toHaveBeenCalled();
  });
});
