import { QueryClient, QueryObserver } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

// vi.mock 会被提升到文件顶部，替身必须用 vi.hoisted 一起提升
const api = vi.hoisted(() => ({
  getAIReportDetail: vi.fn(),
  getAnalysisStatus: vi.fn(),
  summarizeIncident: vi.fn(),
  triggerAnalysis: vi.fn(),
}));
vi.mock("@/api/aiops", () => api);

import { type AnalysisWatch } from "@/lib/analysis-poll";
import { triggerAnalysisMutation } from "./aiops-ai";
import { aiopsKeys } from "./keys";

const watchKey = aiopsKeys.analysisStatus("inc-1");

/** 跟踪状态的键上挂一个观察者：模拟有页面在看这起事件的分析状态 */
function observeWatch(client: QueryClient) {
  const observer = new QueryObserver(client, { queryKey: watchKey, queryFn: () => null, enabled: false });
  return observer.subscribe(() => {});
}

beforeEach(() => {
  for (const call of Object.values(api)) call.mockReset();
});

describe("triggerAnalysisMutation / summarizeIncidentMutation", () => {
  it("触发成功即把跟踪状态置为 running，轮询随即开始", async () => {
    api.triggerAnalysis.mockResolvedValue({ message: "ok", alreadyRunning: false });
    const client = new QueryClient();
    const stopObserving = observeWatch(client);

    await client.getMutationCache().build(client, triggerAnalysisMutation("inc-1")).execute();

    expect(api.triggerAnalysis).toHaveBeenCalledWith("inc-1");
    expect(client.getQueryData<AnalysisWatch>(watchKey)?.phase).toBe("running");
    stopObserving();
  });

  it("触发失败不进入跟踪", async () => {
    api.triggerAnalysis.mockRejectedValue(new Error("forbidden"));
    const client = new QueryClient();
    const stopObserving = observeWatch(client);

    await expect(
      client.getMutationCache().build(client, triggerAnalysisMutation("inc-1")).execute(),
    ).rejects.toThrow("forbidden");
    expect(client.getQueryData(watchKey)).toBeUndefined();
    stopObserving();
  });
});
