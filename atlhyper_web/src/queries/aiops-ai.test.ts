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

    await client.getMutationCache().build(client, triggerAnalysisMutation("inc-1")).execute(undefined);

    expect(api.triggerAnalysis).toHaveBeenCalledWith("inc-1", undefined);
    expect(invalidate).toHaveBeenCalledWith({ queryKey: aiopsKeys.investigation("inc-1") });
  });

  it("补充说明后重新调查：说明交给这一次触发", async () => {
    api.triggerAnalysis.mockResolvedValue({ message: "ok", alreadyRunning: false });
    const client = new QueryClient();
    await client.getMutationCache().build(client, triggerAnalysisMutation("inc-1")).execute("dd 是故意的");
    expect(api.triggerAnalysis).toHaveBeenLastCalledWith("inc-1", "dd 是故意的");
  });

  it("触发失败不重取", async () => {
    api.triggerAnalysis.mockRejectedValue(new Error("forbidden"));
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, "invalidateQueries");

    await expect(client.getMutationCache().build(client, triggerAnalysisMutation("inc-1")).execute(undefined)).rejects.toThrow("forbidden");
    expect(invalidate).not.toHaveBeenCalled();
  });
});
