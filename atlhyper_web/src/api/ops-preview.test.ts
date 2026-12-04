import { describe, expect, it, vi } from "vitest";

const request = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock("./request", () => request);

import { opsKeys } from "@/queries/keys-ui";
import { getOpsPreview } from "./ops-preview";

describe("getOpsPreview", () => {
  it("调副本数时把填的数带给后端（算放不放得下）；没填不带", async () => {
    request.get.mockResolvedValue({ data: {} });
    await getOpsPreview("c1", { kind: "deployment", action: "scale", namespace: "shop", name: "web", replicas: 4 });
    expect(request.get.mock.calls[0][1]).toEqual({ cluster_id: "c1", kind: "deployment", action: "scale", namespace: "shop", name: "web", replicas: 4 });
    await getOpsPreview("c1", { kind: "deployment", action: "scale", namespace: "shop", name: "web" });
    expect(request.get.mock.calls[1][1]).not.toHaveProperty("replicas");
  });

  it("填的数不同是不同的查询", () => {
    const base = { kind: "deployment", action: "scale", namespace: "shop", name: "web" } as const;
    expect(opsKeys.preview("c1", { ...base, replicas: 3 })).not.toEqual(opsKeys.preview("c1", { ...base, replicas: 4 }));
  });
});
