import { describe, expect, it } from "vitest";
import { fill } from "./template";

describe("fill", () => {
  it("按名字填参数，没给的占位原样保留（漏传一眼能看出来）", () => {
    expect(fill("{nodes} 个节点 · {pods} 个 Pod", { nodes: 6, pods: 64 })).toBe("6 个节点 · 64 个 Pod");
    expect(fill("要「{level}」权限", {})).toBe("要「{level}」权限");
  });
});
