import { describe, expect, it, vi } from "vitest";

const request = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock("./request", () => request);

import { triggerAnalysis } from "./aiops";

describe("triggerAnalysis", () => {
  it("补充说明后重新调查：说明随请求带给后端；没写说明时不带", async () => {
    request.post.mockResolvedValue({ data: { message: "ok", alreadyRunning: false } });
    await triggerAnalysis("inc-1", "这是测试对象，dd 是故意的");
    expect(request.post.mock.calls[0]).toEqual(["/api/v2/aiops/ai/analyze", { incidentId: "inc-1", note: "这是测试对象，dd 是故意的" }]);
    await triggerAnalysis("inc-1");
    expect(request.post.mock.calls[1]).toEqual(["/api/v2/aiops/ai/analyze", { incidentId: "inc-1" }]);
  });
});
